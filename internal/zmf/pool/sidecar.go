package pool

// P2 sidecar: every image that enters the pool gets a same-named ".zmf.json"
// next to it. The sidecar is the recovery source when the SQLite file is
// damaged, so it carries exactly the 11 fields the spec lists and nothing else.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	// SidecarSchema is the only accepted sidecar schema tag.
	SidecarSchema = "zmf-sidecar-v1"
	// SidecarSuffix is appended to the image file name: a.png -> a.png.zmf.json.
	SidecarSuffix = ".zmf.json"
)

// SidecarPath is the sidecar path for an image path.
func SidecarPath(imagePath string) string { return imagePath + SidecarSuffix }

// WriteSidecar writes the sidecar next to imagePath. The write is atomic
// (temp file + rename) so a crash never leaves a half-written sidecar that
// would later be scanned by the recovery path.
func WriteSidecar(imagePath string, card PoolCard) error {
	imagePath = strings.TrimSpace(imagePath)
	if imagePath == "" {
		return fmt.Errorf("%w: 图片路径为空", ErrInvalidArgument)
	}
	if strings.TrimSpace(card.ImageID) == "" {
		return fmt.Errorf("%w: image_id 为空", ErrInvalidArgument)
	}
	if strings.TrimSpace(card.CardID) == "" {
		return fmt.Errorf("%w: card_id 为空", ErrInvalidArgument)
	}

	card.Schema = SidecarSchema
	if len(card.SpecJSON) == 0 {
		card.SpecJSON = json.RawMessage("{}")
	}
	if card.LikedAt.IsZero() {
		card.LikedAt = time.Now().UTC()
	}

	payload, err := json.MarshalIndent(card, "", "  ")
	if err != nil {
		return fmt.Errorf("编码 sidecar: %w", err)
	}
	payload = append(payload, '\n')

	dir := filepath.Dir(imagePath)
	if dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("创建 sidecar 目录: %w", err)
		}
	}
	target := SidecarPath(imagePath)
	temp := target + ".tmp"
	if err := os.WriteFile(temp, payload, 0o644); err != nil {
		return fmt.Errorf("写 sidecar 临时文件: %w", err)
	}
	if err := os.Rename(temp, target); err != nil {
		_ = os.Remove(temp)
		return fmt.Errorf("落盘 sidecar: %w", err)
	}
	return nil
}

// ReadSidecar parses one sidecar file. Unknown keys, a wrong schema tag and a
// missing liked_at are all rejected: recovery must not invent data.
func ReadSidecar(sidecarPath string) (PoolCard, error) {
	raw, err := os.ReadFile(sidecarPath)
	if err != nil {
		return PoolCard{}, fmt.Errorf("读取 sidecar: %w", err)
	}
	var card PoolCard
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&card); err != nil {
		return PoolCard{}, fmt.Errorf("%w: sidecar 解析失败: %v", ErrInvalidArgument, err)
	}
	if card.Schema != SidecarSchema {
		return PoolCard{}, fmt.Errorf("%w: sidecar schema=%q，期望 %q", ErrInvalidArgument, card.Schema, SidecarSchema)
	}
	if strings.TrimSpace(card.ImageID) == "" {
		return PoolCard{}, fmt.Errorf("%w: sidecar 缺 image_id", ErrInvalidArgument)
	}
	if strings.TrimSpace(card.CardID) == "" {
		return PoolCard{}, fmt.Errorf("%w: sidecar 缺 card_id", ErrInvalidArgument)
	}
	if card.LikedAt.IsZero() {
		return PoolCard{}, fmt.Errorf("%w: sidecar 缺 liked_at", ErrInvalidArgument)
	}
	if len(card.SpecJSON) == 0 {
		card.SpecJSON = json.RawMessage("{}")
	}
	return card, nil
}
