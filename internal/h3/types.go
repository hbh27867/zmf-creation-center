// Package h3 implements the MiniMax-H3 video task contract and ZMF clip storage
// boundary. The default service uses MockClient; constructing HTTPClient is an
// explicit opt-in to a paid external service.
package h3

import "time"

// Orientation is the assembled ZMF frame orientation.
type Orientation string

const (
	Landscape Orientation = "landscape"
	Portrait  Orientation = "portrait"
)

// Status is the local clip lifecycle. Unknown is a reconciliation state, never
// an instruction to submit the same work again.
type Status string

const (
	StatusSubmitting Status = "submitting"
	StatusSubmitted  Status = "submitted"
	StatusRunning    Status = "running"
	StatusSucceeded  Status = "succeeded"
	StatusFailed     Status = "failed"
	StatusCancelled  Status = "cancelled"
	StatusUnknown    Status = "unknown"
)

// Verdict is a human review result. H3 task success does not imply pass.
type Verdict string

const (
	VerdictPending Verdict = "pending"
	VerdictPass    Verdict = "pass"
	VerdictReject  Verdict = "reject"
)

// VerdictReason is the frozen clip review vocabulary.
type VerdictReason string

const (
	ReasonNone                VerdictReason = "none"
	ReasonMotionFail          VerdictReason = "motion_fail"
	ReasonSeriesMismatch      VerdictReason = "series_mismatch"
	ReasonIdentityDrift       VerdictReason = "identity_drift"
	ReasonCompositionFail     VerdictReason = "composition_fail"
	ReasonCameraMotionFail    VerdictReason = "camera_motion_fail"
	ReasonDurationMismatch    VerdictReason = "duration_mismatch"
	ReasonResolutionMismatch  VerdictReason = "resolution_mismatch"
	ReasonAudioFail           VerdictReason = "audio_fail"
	ReasonTextError           VerdictReason = "text_error"
	ReasonVisualArtifact      VerdictReason = "visual_artifact"
	ReasonContentPolicy       VerdictReason = "content_policy"
	ReasonSourceImageMismatch VerdictReason = "source_image_mismatch"
	ReasonContinuityFail      VerdictReason = "continuity_fail"
	ReasonOther               VerdictReason = "other"
)

// Clip is the persistent H3 record. CostUSD remains zero until a verified
// pricing source is supplied; the official task response exposes usage, not a
// monetary charge.
type Clip struct {
	ID            string        `json:"id"`
	SeriesID      string        `json:"series_id"`
	SlotID        string        `json:"slot_id"`
	ImageID       string        `json:"image_id"`
	Orientation   Orientation   `json:"orientation"`
	H3Prompt      string        `json:"h3_prompt"`
	H3TaskID      string        `json:"h3_task_id"`
	Resolution    string        `json:"resolution"`
	Duration      int           `json:"duration"`
	Status        Status        `json:"status"`
	RetryCount    int           `json:"retry_count"`
	CostUSD       float64       `json:"cost_usd"`
	FilePath      string        `json:"file_path"`
	Verdict       Verdict       `json:"verdict"`
	VerdictReason VerdictReason `json:"verdict_reason"`
	CreatedAt     time.Time     `json:"created_at"`

	// DownloadURL is transient and must not be treated as durable storage.
	DownloadURL  string `json:"download_url,omitempty"`
	ErrorCode    string `json:"error_code,omitempty"`
	ErrorMessage string `json:"error_message,omitempty"`
}

// PromptFields contains only delivery-template slots. There is deliberately no
// free-form prompt field in the submission contract.
type PromptFields struct {
	FirstFrameAnchor    string `json:"first_frame_anchor"`
	SubjectLock         string `json:"subject_lock"`
	VisualSystem        string `json:"visual_system"`
	SeriesID            string `json:"series_id"`
	SlotID              string `json:"slot_id"`
	ImageID             string `json:"image_id"`
	Orientation         string `json:"orientation"`
	MotionArc           string `json:"motion_arc"`
	CameraMotion        string `json:"camera_motion"`
	NegativeConstraints string `json:"negative_constraints"`
	OverallSoundscape   string `json:"overall_soundscape"`
	NonDiegeticMusic    string `json:"non_diegetic_music"`
}

// CreateClipInput is the local API input. ImageURL must be a public HTTPS URL,
// an official mm_file:// reference, or an image data URI; local paths are not
// sent as image_url values.
type CreateClipInput struct {
	ID          string       `json:"id,omitempty"`
	SeriesID    string       `json:"series_id"`
	SlotID      string       `json:"slot_id"`
	ImageID     string       `json:"image_id"`
	ImageURL    string       `json:"image_url"`
	Orientation Orientation  `json:"orientation"`
	Resolution  string       `json:"resolution"`
	Duration    int          `json:"duration"`
	Prompt      PromptFields `json:"prompt_fields"`
	RetryOf     string       `json:"retry_of,omitempty"`
}

// Request contains only fields verified in the official H3 V2 OpenAPI.
type Request struct {
	Prompt     string
	ImageURL   string
	Resolution string
	Duration   int
}

// TaskResult is the verified subset of the official Query Task response.
type TaskResult struct {
	TaskID       string
	Status       string
	URL          string
	ErrorCode    string
	ErrorMessage string
	Resolution   string
	Duration     int
}

// MaxRetries is the hard retry ceiling. RetryCount == MaxRetries disables retry.
const MaxRetries = 3
