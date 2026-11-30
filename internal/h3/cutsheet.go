package h3

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/hbh27867/zmf-creation-center/client/internal/appdir"
)

// CutSheet is the JSON export manifest. Only human-passed, downloaded clips are
// included; a successful H3 task alone is insufficient.
type CutSheet struct {
	SeriesID    string    `json:"series_id"`
	GeneratedAt time.Time `json:"generated_at"`
	Path        string    `json:"path"`
	Clips       []Clip    `json:"clips"`
}

// ExportCutSheet copies pass clips to
// appdir.Root()/series/{seriesID}/clips/{orientation} and writes cut_sheet.json
// at series level plus an orientation-level manifest in each exported folder.
func (s *Service) ExportCutSheet(ctx context.Context, seriesID string) (CutSheet, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Repo == nil {
		return CutSheet{}, failure("not_configured", "H3 service is not configured", 503)
	}
	seriesID = strings.TrimSpace(seriesID)
	if !safeSegment(seriesID) {
		return CutSheet{}, invalid("series_id must be a path-safe identifier")
	}
	if err := ctx.Err(); err != nil {
		return CutSheet{}, err
	}
	clips, err := s.Repo.ListBySeries(seriesID)
	if err != nil {
		return CutSheet{}, err
	}
	sort.SliceStable(clips, func(i, j int) bool {
		if clips[i].SlotID != clips[j].SlotID {
			return clips[i].SlotID < clips[j].SlotID
		}
		if clips[i].Orientation != clips[j].Orientation {
			return clips[i].Orientation < clips[j].Orientation
		}
		return clips[i].CreatedAt.Before(clips[j].CreatedAt)
	})
	root := s.Root
	if root == "" {
		root = appdir.Root()
	}
	seriesDir := filepath.Join(root, "series", seriesID)
	if err := os.MkdirAll(seriesDir, 0o755); err != nil {
		return CutSheet{}, failure("export_failed", "could not create cut_sheet directory", 500)
	}
	manifest := CutSheet{SeriesID: seriesID, GeneratedAt: s.now(), Path: filepath.Join(seriesDir, "cut_sheet.json"), Clips: []Clip{}}
	byOrientation := map[Orientation]*CutSheet{}
	for _, clip := range clips {
		if clip.Verdict != VerdictPass {
			continue
		}
		if clip.SeriesID != seriesID || clip.Status != StatusSucceeded || clip.FilePath == "" {
			return CutSheet{}, failure("export_failed", "a pass clip is missing its series, success state, or local file", 409)
		}
		if clip.Orientation != Landscape && clip.Orientation != Portrait {
			return CutSheet{}, invalid("pass clip has an invalid orientation")
		}
		if err := ctx.Err(); err != nil {
			return CutSheet{}, err
		}
		orientationDir := filepath.Join(seriesDir, "clips", string(clip.Orientation))
		if err := os.MkdirAll(orientationDir, 0o755); err != nil {
			return CutSheet{}, failure("export_failed", "could not create orientation directory", 500)
		}
		name := clip.SlotID + "_" + clip.ID + ".mp4"
		if !safeSegment(clip.SlotID) || !safeSegment(clip.ID) || !safeSegment(name) {
			return CutSheet{}, invalid("pass clip has unsafe export identifiers")
		}
		destination := filepath.Join(orientationDir, name)
		if err := copyRegularFile(clip.FilePath, destination); err != nil {
			return CutSheet{}, failure("export_failed", fmt.Sprintf("could not export clip %s", clip.ID), 500)
		}
		clip.FilePath = destination
		manifest.Clips = append(manifest.Clips, clip)
		group := byOrientation[clip.Orientation]
		if group == nil {
			group = &CutSheet{
				SeriesID:    seriesID,
				GeneratedAt: manifest.GeneratedAt,
				Path:        filepath.Join(orientationDir, "cut_sheet.json"),
				Clips:       []Clip{},
			}
			byOrientation[clip.Orientation] = group
		}
		group.Clips = append(group.Clips, clip)
	}
	if err := writeJSONAtomic(manifest.Path, manifest); err != nil {
		return CutSheet{}, failure("export_failed", "could not write cut_sheet.json", 500)
	}
	for _, group := range byOrientation {
		if err := writeJSONAtomic(group.Path, *group); err != nil {
			return CutSheet{}, failure("export_failed", "could not write orientation cut_sheet.json", 500)
		}
	}
	return manifest, nil
}

func copyRegularFile(source, destination string) error {
	src, err := os.Open(source)
	if err != nil {
		return err
	}
	defer src.Close()
	st, err := src.Stat()
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() {
		return errors.New("source is not a regular file")
	}
	if st.Size() == 0 {
		return errors.New("source clip is empty")
	}
	if same, err := sameFile(source, destination); err == nil && same {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(destination), ".h3-export-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = tmp.Close(); _ = os.Remove(tmpName) }()
	if _, err := io.Copy(tmp, src); err != nil {
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, destination)
}

func sameFile(source, destination string) (bool, error) {
	a, err := os.Stat(source)
	if err != nil {
		return false, err
	}
	b, err := os.Stat(destination)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return os.SameFile(a, b), nil
}

func writeJSONAtomic(path string, value any) error {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	tmp, err := os.CreateTemp(filepath.Dir(path), ".h3-manifest-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = tmp.Close(); _ = os.Remove(tmpName) }()
	if _, err := tmp.Write(raw); err != nil {
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}
