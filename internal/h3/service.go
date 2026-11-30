package h3

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/hbh27867/zmf-creation-center/client/internal/appdir"
)

// Service coordinates durable clip state, H3 tasks, downloads and review. Its
// mutex prevents concurrent local duplicate submissions; Repository.Create
// uniqueness is still required for crash/process safety.
type Service struct {
	Client Client
	Repo   Repository
	Root   string
	Now    func() time.Time
	NewID  func() string

	mu sync.Mutex
}

func NewService(client Client, repo Repository) *Service {
	if client == nil {
		client = NewMockClient()
	}
	return &Service{
		Client: client,
		Repo:   repo,
		// Root is resolved lazily through appdir on the first export/download.
		Now:   time.Now,
		NewID: func() string { return uuid.NewString() },
	}
}

func (s *Service) RecoverSubmitting() (int, error) {
	if s == nil || s.Repo == nil {
		return 0, failure("not_configured", "H3 service is not configured", 503)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Repo.RecoverSubmitting()
}

func (s *Service) Submit(ctx context.Context, input CreateClipInput) (Clip, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Repo == nil || s.Client == nil {
		return Clip{}, failure("not_configured", "H3 service is not configured", 503)
	}
	if strings.TrimSpace(input.RetryOf) != "" {
		return s.retryLocked(ctx, input)
	}
	if err := validateCreateInput(input); err != nil {
		return Clip{}, err
	}
	id := strings.TrimSpace(input.ID)
	if id == "" {
		id = s.newID()
	}
	if !safeSegment(id) {
		return Clip{}, invalid("clip id contains unsupported path characters")
	}
	if existing, err := s.Repo.Get(id); err == nil {
		return existingSubmission(existing)
	} else if !errors.Is(err, ErrNotFound) {
		return Clip{}, err
	}
	clip := Clip{
		ID:            id,
		SeriesID:      strings.TrimSpace(input.SeriesID),
		SlotID:        strings.TrimSpace(input.SlotID),
		ImageID:       strings.TrimSpace(input.ImageID),
		Orientation:   input.Orientation,
		Resolution:    input.Resolution,
		Duration:      input.Duration,
		Status:        StatusSubmitting,
		Verdict:       VerdictPending,
		VerdictReason: ReasonNone,
		CreatedAt:     s.now(),
	}
	prompt, err := BuildPrompt(normalizedPrompt(input))
	if err != nil {
		return Clip{}, err
	}
	clip.H3Prompt = prompt
	if err := s.Repo.Create(clip); err != nil {
		if errors.Is(err, ErrDuplicate) {
			if existing, getErr := s.Repo.Get(id); getErr == nil {
				return existingSubmission(existing)
			}
		}
		return clip, err
	}
	return s.dispatchLocked(ctx, clip, input.ImageURL)
}

func existingSubmission(clip Clip) (Clip, error) {
	if clip.Status == StatusSubmitting || clip.Status == StatusUnknown {
		return clip, unknownSubmit()
	}
	return clip, failure("duplicate_submission", "clip ID already exists; retrieve it or use an explicit retry", 409)
}

// Retry is explicit and only accepts a confirmed failed clip. Unknown,
// submitting, running, succeeded and cancelled clips cannot be retried here.
func (s *Service) Retry(ctx context.Context, id, imageURL string) (Clip, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Repo == nil || s.Client == nil {
		return Clip{}, failure("not_configured", "H3 service is not configured", 503)
	}
	original, err := s.Repo.Get(strings.TrimSpace(id))
	if err != nil {
		return Clip{}, err
	}
	input := CreateClipInput{
		SeriesID:    original.SeriesID,
		SlotID:      original.SlotID,
		ImageID:     original.ImageID,
		ImageURL:    imageURL,
		Orientation: original.Orientation,
		Resolution:  original.Resolution,
		Duration:    original.Duration,
		RetryOf:     original.ID,
	}
	return s.retryLocked(ctx, input)
}

func (s *Service) retryLocked(ctx context.Context, input CreateClipInput) (Clip, error) {
	original, err := s.Repo.Get(strings.TrimSpace(input.RetryOf))
	if err != nil {
		return Clip{}, err
	}
	if original.Status == StatusUnknown || original.Status == StatusSubmitting {
		return original, unknownSubmit()
	}
	if original.Status != StatusFailed {
		return original, failure("retry_not_allowed", "only a confirmed failed clip can be retried", 409)
	}
	if original.RetryCount >= MaxRetries {
		return original, &Error{Code: "retry_disabled", Message: ErrRetryDisabled.Error(), HTTPStatus: 409}
	}
	if !validImageURLForClient(input.ImageURL) {
		return original, invalid("image_url must be an HTTPS URL, mm_file reference, or image data URI")
	}
	clip := original
	clip.ID = s.newID()
	clip.H3TaskID = ""
	clip.DownloadURL = ""
	clip.FilePath = ""
	clip.ErrorCode = ""
	clip.ErrorMessage = ""
	clip.Status = StatusSubmitting
	clip.RetryCount++
	clip.CostUSD = 0
	clip.Verdict = VerdictPending
	clip.VerdictReason = ReasonNone
	clip.CreatedAt = s.now()
	if err := s.Repo.Create(clip); err != nil {
		return clip, err
	}
	return s.dispatchLocked(ctx, clip, input.ImageURL)
}

func (s *Service) dispatchLocked(ctx context.Context, clip Clip, imageURL string) (Clip, error) {
	result, err := s.Client.Submit(ctx, Request{
		Prompt:     clip.H3Prompt,
		ImageURL:   imageURL,
		Resolution: clip.Resolution,
		Duration:   clip.Duration,
	})
	if err != nil {
		// Only an explicit, non-unknown client Error proves rejection. Transport
		// errors and unclassified mock failures may occur after acceptance.
		var typed *Error
		definitive := errors.As(err, &typed) && !typed.Unknown && !errors.Is(err, ErrUnknown)
		if definitive {
			clip.Status = StatusFailed
			clip.ErrorCode = typed.Code
			clip.ErrorMessage = typed.Message
		} else {
			clip.Status = StatusUnknown
			clip.ErrorCode = "submit_unknown"
			clip.ErrorMessage = ErrUnknown.Error()
		}
		if updateErr := s.Repo.Update(clip); updateErr != nil {
			return clip, updateErr
		}
		if !definitive {
			return clip, unknownSubmit()
		}
		return clip, remoteFailure("submit", err)
	}
	if strings.TrimSpace(result.TaskID) == "" {
		clip.Status = StatusUnknown
		clip.ErrorCode = "submit_unknown"
		clip.ErrorMessage = ErrUnknown.Error()
		if updateErr := s.Repo.Update(clip); updateErr != nil {
			return clip, updateErr
		}
		return clip, unknownSubmit()
	}
	clip.H3TaskID = result.TaskID
	clip.ErrorCode = result.ErrorCode
	clip.ErrorMessage = result.ErrorMessage
	status, statusErr := localStatus(result.Status)
	if statusErr != nil {
		clip.Status = StatusUnknown
		clip.ErrorCode = "unknown_status"
		clip.ErrorMessage = statusErr.Error()
	} else {
		clip.Status = status
	}
	if updateErr := s.Repo.Update(clip); updateErr != nil {
		return clip, updateErr
	}
	if statusErr != nil {
		return clip, statusErr
	}
	return clip, nil
}

func (s *Service) Get(ctx context.Context, id string) (Clip, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Repo == nil {
		return Clip{}, failure("not_configured", "H3 service is not configured", 503)
	}
	return s.Repo.Get(strings.TrimSpace(id))
}

// Query reconciles a persisted remote task. It never calls Submit.
func (s *Service) Query(ctx context.Context, id string) (Clip, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.queryLocked(ctx, id)
}

func (s *Service) queryLocked(ctx context.Context, id string) (Clip, error) {
	if s.Repo == nil || s.Client == nil {
		return Clip{}, failure("not_configured", "H3 service is not configured", 503)
	}
	clip, err := s.Repo.Get(strings.TrimSpace(id))
	if err != nil {
		return Clip{}, err
	}
	if clip.H3TaskID == "" {
		return clip, failure("task_id_missing", "clip has no remote task ID to reconcile", 409)
	}
	result, err := s.Client.Query(ctx, clip.H3TaskID)
	if err != nil {
		return clip, remoteFailure("query", err)
	}
	clip.ErrorCode = result.ErrorCode
	clip.ErrorMessage = result.ErrorMessage
	status, statusErr := localStatus(result.Status)
	if statusErr != nil {
		clip.Status = StatusUnknown
		clip.ErrorCode = "unknown_status"
		clip.ErrorMessage = statusErr.Error()
		if updateErr := s.Repo.Update(clip); updateErr != nil {
			return clip, updateErr
		}
		return clip, statusErr
	}
	clip.Status = status
	clip.DownloadURL = result.URL
	if result.Resolution != "" {
		clip.Resolution = result.Resolution
	}
	if result.Duration > 0 {
		clip.Duration = result.Duration
	}
	if status == StatusSucceeded && clip.DownloadURL == "" {
		clip.Status = StatusUnknown
		clip.ErrorCode = "result_unavailable"
		clip.ErrorMessage = "H3 succeeded without a download URL; reconcile by query only"
		if updateErr := s.Repo.Update(clip); updateErr != nil {
			return clip, updateErr
		}
		return clip, &Error{Code: "result_unavailable", Message: "H3 succeeded without a download URL; reconcile by query only", HTTPStatus: 502, Unknown: true}
	}
	if err := s.Repo.Update(clip); err != nil {
		return clip, err
	}
	return clip, nil
}

// Refresh queries once and downloads only a succeeded result. It never retries
// submission, including when the local state is unknown.
func (s *Service) Refresh(ctx context.Context, id string) (Clip, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	clip, err := s.queryLocked(ctx, id)
	if err != nil {
		return clip, err
	}
	if clip.Status != StatusSucceeded {
		return clip, nil
	}
	return s.downloadLocked(ctx, clip)
}

// Download saves a succeeded clip under series/{id}/clips/{orientation}.
func (s *Service) Download(ctx context.Context, id string) (Clip, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Repo == nil || s.Client == nil {
		return Clip{}, failure("not_configured", "H3 service is not configured", 503)
	}
	clip, err := s.Repo.Get(strings.TrimSpace(id))
	if err != nil {
		return Clip{}, err
	}
	return s.downloadLocked(ctx, clip)
}

func (s *Service) downloadLocked(ctx context.Context, clip Clip) (Clip, error) {
	if clip.Status != StatusSucceeded {
		return clip, failure("not_succeeded", "only a succeeded clip can be downloaded", 409)
	}
	if clip.DownloadURL == "" {
		return clip, failure("download_url_missing", "clip has no download URL; refresh the task first", 409)
	}
	destination, err := s.clipPath(clip)
	if err != nil {
		return clip, err
	}
	if st, statErr := os.Stat(destination); statErr == nil && st.Mode().IsRegular() && st.Size() > 0 {
		clip.FilePath = destination
		return clip, s.Repo.Update(clip)
	}
	if err := s.Client.Download(ctx, clip.DownloadURL, destination); err != nil {
		return clip, remoteFailure("download", err)
	}
	clip.FilePath = destination
	if err := s.Repo.Update(clip); err != nil {
		return clip, err
	}
	return clip, nil
}

func (s *Service) SetVerdict(ctx context.Context, id string, verdict Verdict, reason VerdictReason) (Clip, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Repo == nil {
		return Clip{}, failure("not_configured", "H3 service is not configured", 503)
	}
	clip, err := s.Repo.Get(strings.TrimSpace(id))
	if err != nil {
		return Clip{}, err
	}
	if clip.Status != StatusSucceeded || clip.FilePath == "" {
		return clip, failure("verdict_not_ready", "verdict requires a succeeded and downloaded clip", 409)
	}
	if !validVerdict(verdict, reason) {
		return clip, invalid("invalid verdict or verdict_reason")
	}
	clip.Verdict = verdict
	clip.VerdictReason = reason
	if err := s.Repo.Update(clip); err != nil {
		return Clip{}, err
	}
	return clip, nil
}

func (s *Service) CanRetry(clip Clip) bool {
	return clip.Status == StatusFailed && clip.RetryCount < MaxRetries
}

func validateCreateInput(input CreateClipInput) error {
	if !safeSegment(strings.TrimSpace(input.SeriesID)) || !safeSegment(strings.TrimSpace(input.SlotID)) || !safeSegment(strings.TrimSpace(input.ImageID)) {
		return invalid("series_id, slot_id and image_id must be non-empty path-safe identifiers")
	}
	if input.Orientation != Landscape && input.Orientation != Portrait {
		return invalid("orientation must be landscape or portrait")
	}
	if !validImageURLForClient(input.ImageURL) {
		return invalid("image_url must be an HTTPS URL, mm_file reference, or image data URI")
	}
	if input.Resolution != "480P" && input.Resolution != "768P" && input.Resolution != "2K" {
		return invalid("resolution must be 480P, 768P, or 2K")
	}
	if input.Duration < 4 || input.Duration > 15 {
		return invalid("duration must be an integer from 4 to 15")
	}
	return nil
}

func validImageURLForClient(raw string) bool {
	if validImageURL(raw) {
		return true
	}
	// A custom/mock client may use a loopback fixture URL. HTTPClient performs
	// its own stricter HTTPS validation before any real request.
	u, err := urlParse(raw)
	return err == nil && u.Scheme == "http" && isLoopback(u.Hostname())
}

// Kept as a small indirection so service validation does not weaken HTTPClient.
func urlParse(raw string) (*url.URL, error) { return url.Parse(strings.TrimSpace(raw)) }

func normalizedPrompt(input CreateClipInput) PromptFields {
	fields := input.Prompt
	fields.SeriesID = strings.TrimSpace(input.SeriesID)
	fields.SlotID = strings.TrimSpace(input.SlotID)
	fields.ImageID = strings.TrimSpace(input.ImageID)
	fields.Orientation = string(input.Orientation)
	return fields
}

func localStatus(remote string) (Status, error) {
	switch remote {
	case "queued":
		return StatusSubmitted, nil
	case "running":
		return StatusRunning, nil
	case "succeeded":
		return StatusSucceeded, nil
	case "failed":
		return StatusFailed, nil
	case "cancelled":
		return StatusCancelled, nil
	default:
		return StatusUnknown, &Error{Code: "unknown_status", Message: "H3 returned an unknown status; reconcile by query only and do not retry", HTTPStatus: 502, Unknown: true}
	}
}

func validVerdict(verdict Verdict, reason VerdictReason) bool {
	switch verdict {
	case VerdictPass:
		return reason == ReasonNone
	case VerdictReject:
		return reason != ReasonNone && validReason(reason)
	default:
		return false
	}
}

func validReason(reason VerdictReason) bool {
	switch reason {
	case ReasonMotionFail, ReasonSeriesMismatch, ReasonIdentityDrift,
		ReasonCompositionFail, ReasonCameraMotionFail, ReasonDurationMismatch,
		ReasonResolutionMismatch, ReasonAudioFail, ReasonTextError,
		ReasonVisualArtifact, ReasonContentPolicy, ReasonSourceImageMismatch,
		ReasonContinuityFail, ReasonOther:
		return true
	default:
		return false
	}
}

func safeSegment(value string) bool {
	return value != "" && value != "." && value != ".." &&
		!strings.ContainsAny(value, "/\\:\x00\r\n\t") &&
		filepath.Base(value) == value && filepath.Clean(value) == value
}

func (s *Service) clipPath(clip Clip) (string, error) {
	if !safeSegment(clip.SeriesID) || !safeSegment(clip.ID) ||
		(clip.Orientation != Landscape && clip.Orientation != Portrait) {
		return "", invalid("clip contains unsafe export identifiers")
	}
	root := s.Root
	if root == "" {
		root = appdir.Root()
	}
	return filepath.Join(root, "series", clip.SeriesID, "clips", string(clip.Orientation), clip.ID+".mp4"), nil
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) newID() string {
	if s.NewID != nil {
		return s.NewID()
	}
	return uuid.NewString()
}

func (s *Service) String() string {
	return fmt.Sprintf("H3 service (root=%q)", s.Root)
}
