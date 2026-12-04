package gene

// P8 任务七（阻断项 B3）：把历史 406 批的产物扫进候选缓存。
//
// 扫描只读字节流算 SHA-256，不做图像解码：真机上解码四百张会白白占用显存与
// 时间，而候选缓存只需要「有哪些图」。单个文件读失败只记一条 warning，继续处理
// 其余文件，绝不中断整批。

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/hbh27867/zmf-creation-center/client/internal/appdir"
)

// BatchDirEnv 可覆盖批次目录；默认是 <appdir.Root()>/406-batch。
const BatchDirEnv = "ZMF_406_BATCH_DIR"

// DefaultBatchDir resolves the historical batch directory.
func DefaultBatchDir() string {
	if value := strings.TrimSpace(os.Getenv(BatchDirEnv)); value != "" {
		return value
	}
	return filepath.Join(appdir.Root(), "406-batch")
}

// BatchImage is one scanned PNG.
type BatchImage struct {
	ImageID string `json:"image_id"`
	TaskID  string `json:"task_id"`
	Path    string `json:"path"`
	SHA256  string `json:"sha256"`
}

// InitReport is what one initialisation did.
type InitReport struct {
	Total      int      `json:"total"`
	NewEntries int      `json:"new_entries"`
	Skipped    int      `json:"skipped"`
	Warnings   []string `json:"warnings"`
}

// readFile is a seam so a test can simulate one unreadable file. Production
// always uses os.ReadFile.
var readFile = os.ReadFile

// ScanBatchDir walks dir recursively and collects every .png.
//
// The second return value is the warning list: a file that cannot be read, a
// missing sidecar and a broken sidecar each add one entry. A directory that
// cannot be read at all is an error.
func ScanBatchDir(dir string) ([]BatchImage, []string, error) {
	root := strings.TrimSpace(dir)
	if root == "" {
		return nil, nil, fmt.Errorf("%w: 批次目录为空", ErrInvalidArgument)
	}
	info, err := os.Stat(root)
	if err != nil {
		return nil, nil, fmt.Errorf("gene: 读取批次目录失败: %w", err)
	}
	if !info.IsDir() {
		return nil, nil, fmt.Errorf("%w: 批次路径不是目录", ErrInvalidArgument)
	}

	var images []BatchImage
	warnings := []string{}
	walkErr := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkError error) error {
		if walkError != nil {
			warnings = append(warnings, fmt.Sprintf("%s: 遍历失败", path))
			return nil
		}
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".png") {
			return nil
		}
		raw, readErr := readFile(path)
		if readErr != nil {
			warnings = append(warnings, fmt.Sprintf("%s: 读取失败", entry.Name()))
			return nil
		}
		sum := sha256.Sum256(raw)
		image := BatchImage{
			ImageID: strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name())),
			Path:    path,
			SHA256:  hex.EncodeToString(sum[:]),
		}
		sidecar := path + ".zmf.json"
		data, sideErr := readFile(sidecar)
		if sideErr != nil {
			warnings = append(warnings, fmt.Sprintf("%s: 没有 sidecar，image_id 取文件名", entry.Name()))
			images = append(images, image)
			return nil
		}
		var payload struct {
			ImageID string `json:"image_id"`
			TaskID  string `json:"task_id"`
		}
		if err := json.Unmarshal(data, &payload); err != nil {
			warnings = append(warnings, fmt.Sprintf("%s: sidecar 不是合法 JSON", entry.Name()))
			images = append(images, image)
			return nil
		}
		if trimmed := strings.TrimSpace(payload.ImageID); trimmed != "" {
			image.ImageID = trimmed
		}
		image.TaskID = strings.TrimSpace(payload.TaskID)
		images = append(images, image)
		return nil
	})
	if walkErr != nil {
		return nil, warnings, walkErr
	}
	return images, warnings, nil
}

// Init406Cache scans root and writes every image into the candidate cache.
// Re-running is a no-op for rows that already exist, so the batch can be
// initialised repeatedly.
func (s *Store) Init406Cache(root string) (InitReport, error) {
	images, warnings, err := ScanBatchDir(root)
	if err != nil {
		return InitReport{Warnings: warnings}, err
	}
	ids := make([]string, 0, len(images))
	for _, image := range images {
		ids = append(ids, image.ImageID)
	}
	report, err := s.InitCandidateCacheReport(ids, time.Now().UTC().Format("2006-01-02"))
	if err != nil {
		return InitReport{Total: len(images), Warnings: warnings}, err
	}
	return InitReport{
		Total:      len(images),
		NewEntries: report.Inserted,
		Skipped:    report.Skipped,
		Warnings:   warnings,
	}, nil
}

// Init406API serves POST /api/zmf/gene/init-406.
type Init406API struct {
	Store *Store
	// BatchDir resolves the batch directory; nil means DefaultBatchDir.
	BatchDir func() string
}

// Handler serves the one route of this API.
func (a *Init406API) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/zmf/gene/init-406", a.handleInit)
	return mux
}

func (a *Init406API) handleInit(w http.ResponseWriter, r *http.Request) {
	if a == nil || a.Store == nil {
		writeGeneError(w, http.StatusServiceUnavailable, "GENE_NOT_CONFIGURED", "基因库未配置")
		return
	}
	_, total, err := a.Store.CandidateCounts()
	if err != nil {
		writeGeneError(w, http.StatusInternalServerError, "GENE_INTERNAL", "读取候选缓存失败")
		return
	}
	if total > 0 {
		// 已经有记录就不再扫描：重复扫描只会把同一批再走一遍。
		writeGeneJSON(w, http.StatusConflict, map[string]any{
			"code":           "already_initialized",
			"error":          "候选缓存已经初始化过",
			"existing_count": total,
		})
		return
	}
	dir := DefaultBatchDir()
	if a.BatchDir != nil {
		dir = a.BatchDir()
	}
	report, err := a.Store.Init406Cache(dir)
	if err != nil {
		writeGeneError(w, http.StatusInternalServerError, "GENE_INTERNAL", "扫描历史批次失败："+err.Error())
		return
	}
	writeGeneJSON(w, http.StatusOK, report)
}
