package nightrun

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

// JSONLEventWriter writes one structured, secret-free event per line and syncs
// before returning. It never serializes GenerateRequest or executor errors.
type JSONLEventWriter struct {
	mu   sync.Mutex
	file *os.File
}

func NewJSONLEventWriter(path string) (*JSONLEventWriter, error) {
	if path == "" {
		return nil, Invalid("LOG_PATH_REQUIRED", "JSONL 日志路径不能为空")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	return &JSONLEventWriter{file: file}, nil
}

func (w *JSONLEventWriter) LogEvent(event Event) error {
	if w == nil || w.file == nil {
		return Invalid("LOG_CLOSED", "JSONL 日志未打开")
	}
	event.Message = safeMessage(event.Message)
	raw, err := json.Marshal(event)
	if err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, err := w.file.Write(append(raw, '\n')); err != nil {
		return err
	}
	return w.file.Sync()
}

func (w *JSONLEventWriter) Close() error {
	if w == nil || w.file == nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	err := w.file.Close()
	w.file = nil
	return err
}
