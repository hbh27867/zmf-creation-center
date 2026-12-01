package nightrun

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

const MaxLogTailBytes = 6000

// ProcessIdentity makes PID reuse visible: a PID alone is never an identity.
// RunToken changes on every Record so one process can host several runs.
type ProcessIdentity struct {
	PID        int       `json:"pid"`
	CreatedAt  time.Time `json:"created_at"`
	RecordedAt time.Time `json:"recorded_at"`
	RunToken   string    `json:"run_token,omitempty"`
}

func (p ProcessIdentity) Valid() bool { return p.PID > 0 && !p.CreatedAt.IsZero() }

func ProcessIdentityMatches(expected, current ProcessIdentity) bool {
	return expected.Valid() && current.Valid() && expected.PID == current.PID && expected.CreatedAt.Equal(current.CreatedAt)
}

// stopTargetsRun reports whether a stop request still addresses the recorded
// run. A request written with no recorded run applies to the next start.
func stopTargetsRun(target *ProcessIdentity, identity ProcessIdentity, recorded bool) bool {
	return target == nil || (recorded && target.RunToken != "" && target.RunToken == identity.RunToken)
}

func newRunToken() string {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return ""
	}
	return hex.EncodeToString(raw[:])
}

type stopRequest struct {
	RequestedAt time.Time        `json:"requested_at"`
	Target      *ProcessIdentity `json:"target,omitempty"`
}

type ProcessProbe func(ctx context.Context, pid int) (ProcessIdentity, bool)

type ControllerStatus struct {
	Status           string      `json:"status"` // running, exited, stop_requested
	PID              int         `json:"pid"`
	ProcessCreatedAt *time.Time  `json:"process_created_at,omitempty"`
	Exited           bool        `json:"exited"`
	StopRequested    bool        `json:"stop_requested"`
	Locks            []Lock      `json:"locks"`
	ComfyUI          QueueStatus `json:"comfyui"`
	LogTail          string      `json:"log_tail"`
	LogTailBytes     int         `json:"log_tail_bytes"`
}

type QueueStatus struct {
	Reachable bool   `json:"reachable"`
	Running   int    `json:"running"`
	Pending   int    `json:"pending"`
	Error     string `json:"error,omitempty"`
}

type ControllerConfig struct {
	Dir          string
	LogPath      string
	ComfyUIURL   string
	HTTPClient   *http.Client
	ProbeProcess ProcessProbe
	ListLocks    func(ctx context.Context) ([]Lock, error)
}

// Controller is the durable process/lock/queue observation boundary. It never
// submits work. Missing state means exited, not running.
type Controller struct {
	cfg ControllerConfig
}

func NewController(cfg ControllerConfig) *Controller {
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: 2 * time.Second}
	}
	if cfg.ProbeProcess == nil {
		cfg.ProbeProcess = processIdentity
	}
	return &Controller{cfg: cfg}
}

func (c *Controller) SetComfyUIURL(url string) { c.cfg.ComfyUIURL = url }

func (c *Controller) statePath() string { return filepath.Join(c.cfg.Dir, "controller.json") }
func (c *Controller) stopPath() string  { return filepath.Join(c.cfg.Dir, "stop_requested") }

func (c *Controller) Record(ctx context.Context, identity ProcessIdentity) error {
	if !identity.Valid() {
		return Invalid("INVALID_PROCESS_IDENTITY", "pid 与进程创建时间不能为空")
	}
	if c.cfg.Dir == "" {
		return Invalid("CONTROLLER_NOT_CONFIGURED", "控制器目录未配置")
	}
	if err := os.MkdirAll(c.cfg.Dir, 0o700); err != nil {
		return err
	}
	if stop, ok := c.readStop(); ok && !stopTargetsRun(stop.Target, identity, true) {
		if err := os.Remove(c.stopPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	identity.RecordedAt = time.Now().UTC()
	identity.RunToken = newRunToken()
	if err := atomicWriteFile(c.statePath(), identity); err != nil {
		return err
	}
	return nil
}

func atomicWriteFile(path string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".controller-*")
	if err != nil {
		return err
	}
	tmp := file.Name()
	defer os.Remove(tmp)
	if _, err = file.Write(raw); err != nil {
		file.Close()
		return err
	}
	if err = file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		// os.Rename does not replace an existing file on Windows.
		if removeErr := os.Remove(path); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			return err
		}
		return os.Rename(tmp, path)
	}
	return nil
}

func (c *Controller) readIdentity() (ProcessIdentity, bool) {
	file, err := os.Open(c.statePath())
	if err != nil {
		return ProcessIdentity{}, false
	}
	defer file.Close()
	var identity ProcessIdentity
	if json.NewDecoder(io.LimitReader(file, 64<<10)).Decode(&identity) != nil {
		return ProcessIdentity{}, false
	}
	return identity, identity.Valid()
}

func (c *Controller) RequestStop(ctx context.Context) error {
	if err := os.MkdirAll(c.cfg.Dir, 0o700); err != nil {
		return err
	}
	request := stopRequest{RequestedAt: time.Now().UTC()}
	if identity, ok := c.readIdentity(); ok {
		request.Target = &identity
	}
	if err := atomicWriteFile(c.stopPath(), request); err != nil {
		return err
	}
	// Close the restart race: between the read above and this write, Record may
	// have replaced controller.json with a fresh RunToken. Re-read and, if the
	// token moved (or a run appeared where none was recorded), rewrite the stop
	// request against the current identity so a stale target cannot shadow the
	// new run. Chosen over a directory-level file lock: it needs no OS-specific
	// locking syscall and is directly unit-testable.
	if current, ok := c.readIdentity(); ok {
		if request.Target == nil || request.Target.RunToken != current.RunToken {
			rewrite := stopRequest{RequestedAt: time.Now().UTC(), Target: &current}
			return atomicWriteFile(c.stopPath(), rewrite)
		}
	}
	return nil
}

func (c *Controller) readStop() (stopRequest, bool) {
	file, err := os.Open(c.stopPath())
	if err != nil {
		return stopRequest{}, false
	}
	defer file.Close()
	var request stopRequest
	if json.NewDecoder(io.LimitReader(file, 64<<10)).Decode(&request) != nil {
		return stopRequest{}, false
	}
	return request, true
}

func (c *Controller) StopRequested() bool {
	request, ok := c.readStop()
	if !ok {
		return false
	}
	identity, recorded := c.readIdentity()
	return stopTargetsRun(request.Target, identity, recorded)
}

func (c *Controller) Status(ctx context.Context) (ControllerStatus, error) {
	status := ControllerStatus{Status: "exited", Exited: true, Locks: []Lock{}}
	status.StopRequested = c.StopRequested()
	if c.cfg.Dir == "" {
		return status, Invalid("CONTROLLER_NOT_CONFIGURED", "控制器目录未配置")
	}
	identity, ok := c.readIdentity()
	if ok {
		status.PID, status.ProcessCreatedAt = identity.PID, &identity.CreatedAt
		current, alive := c.cfg.ProbeProcess(ctx, identity.PID)
		if alive && ProcessIdentityMatches(identity, current) {
			status.Status, status.Exited = "running", false
			if status.StopRequested {
				status.Status = "stop_requested"
			}
		}
	}
	if c.cfg.ListLocks != nil {
		locks, err := c.cfg.ListLocks(ctx)
		if err != nil {
			return status, err
		}
		status.Locks = locks
	}
	if c.cfg.ComfyUIURL != "" {
		status.ComfyUI = c.queueStatus(ctx)
	}
	if c.cfg.LogPath != "" {
		tail, err := ReadLogTail(c.cfg.LogPath, MaxLogTailBytes)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return status, err
		}
		status.LogTail, status.LogTailBytes = tail, len(tail)
	}
	return status, nil
}

func (c *Controller) queueStatus(ctx context.Context) QueueStatus {
	status := QueueStatus{}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(c.cfg.ComfyUIURL, "/")+"/queue", nil)
	if err != nil {
		status.Error = "queue URL invalid"
		return status
	}
	response, err := c.cfg.HTTPClient.Do(req)
	if err != nil {
		status.Error = "ComfyUI /queue unreachable"
		return status
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		status.Error = fmt.Sprintf("ComfyUI /queue HTTP %d", response.StatusCode)
		return status
	}
	var payload struct {
		QueueRunning []json.RawMessage `json:"queue_running"`
		QueuePending []json.RawMessage `json:"queue_pending"`
	}
	if err := decodeLimited(response.Body, 8<<20, &payload); err != nil {
		status.Error = "invalid queue response"
		return status
	}
	status.Reachable, status.Running, status.Pending = true, len(payload.QueueRunning), len(payload.QueuePending)
	return status
}

// ReadLogTail returns at most limit bytes, including when the file is enormous.
func ReadLogTail(path string, limit int) (string, error) {
	if limit <= 0 {
		limit = MaxLogTailBytes
	}
	if limit > MaxLogTailBytes {
		limit = MaxLogTailBytes
	}
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return "", err
	}
	offset := info.Size() - int64(limit)
	if offset < 0 {
		offset = 0
	}
	buf := make([]byte, info.Size()-offset)
	if _, err := file.ReadAt(buf, offset); err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	tail := strings.ToValidUTF8(string(buf), "\uFFFD")
	if len(tail) > limit {
		tail = tail[:limit]
		for !utf8.ValidString(tail) && len(tail) > 0 {
			tail = tail[:len(tail)-1]
		}
	}
	return tail, nil
}
