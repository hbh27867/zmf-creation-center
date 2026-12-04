package gene

// P3.5 default source adapter: one generation record per image on disk.
//
// The record lives at <dataDir>/specs/<image_id>.json and carries exactly what
// the spec mapping reads (see SpecSourceData). Nothing here opens a socket: the
// file path is the whole interface, so a batch run is provably cloud-free.
//
// The file is a flat JSON object:
//
//	{
//	  "image_id": "...",              // optional, the file name wins when absent
//	  "source_image_sha256": "...",   // required by the mapping
//	  "ratio": "16:9",
//	  "prompt_compiled": "...",
//	  "negative_full": "...",
//	  "negative_baseline": ["..."],
//	  "palette": ["#1B2A41", "#C8A165"],
//	  "post": "...",
//	  "mood": "...",
//	  "story": "...",
//	  "image_path": "D:/works/a.png", // optional, where the image lives
//	  "spec": { "subject_type": "...", ... }   // or "spec_json"
//	}
//
// A missing file, a malformed file or a file without a spec section all return
// ErrSourceIncomplete, which the queue records as a failed row with a reason
// instead of writing a guessed card.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// FileSpecSource reads generation records from a directory of JSON files.
type FileSpecSource struct {
	// Dir is the directory holding <image_id>.json.
	Dir string
}

// NewFileSpecSource returns a source rooted at dir.
func NewFileSpecSource(dir string) *FileSpecSource {
	return &FileSpecSource{Dir: strings.TrimSpace(dir)}
}

// specFileDoc is the on-disk shape. Unknown keys are ignored so a record may
// carry more than the mapping reads.
type specFileDoc struct {
	ImageID           string          `json:"image_id"`
	SourceImageSHA256 string          `json:"source_image_sha256"`
	Ratio             string          `json:"ratio"`
	PromptCompiled    string          `json:"prompt_compiled"`
	NegativeFull      string          `json:"negative_full"`
	NegativeBaseline  []string        `json:"negative_baseline"`
	Palette           []string        `json:"palette"`
	Post              string          `json:"post"`
	Mood              string          `json:"mood"`
	Story             string          `json:"story"`
	ImagePath         string          `json:"image_path"`
	Spec              json.RawMessage `json:"spec"`
	SpecJSON          json.RawMessage `json:"spec_json"`
}

// Path returns the record path of one image.
func (s *FileSpecSource) Path(imageID string) string {
	return filepath.Join(s.Dir, strings.TrimSpace(imageID)+".json")
}

// LoadSpecSource reads one image's generation record.
func (s *FileSpecSource) LoadSpecSource(imageID string) (SpecSourceData, error) {
	imageID = strings.TrimSpace(imageID)
	if imageID == "" {
		return SpecSourceData{}, fmt.Errorf("%w: imageID 为空", ErrInvalidArgument)
	}
	// image_id is a request field and it is concatenated into a path, so it
	// must not be able to leave the specs directory.
	if filepath.Base(imageID) != imageID || strings.ContainsAny(imageID, `/\`) {
		return SpecSourceData{}, fmt.Errorf("%w: image_id 含路径分隔符", ErrInvalidArgument)
	}
	if s == nil || strings.TrimSpace(s.Dir) == "" {
		return SpecSourceData{}, fmt.Errorf("%w: 未配置出图单目录", ErrInvalidArgument)
	}
	path := s.Path(imageID)
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return SpecSourceData{}, fmt.Errorf("%w: %s 没有出图单文件（%s）", ErrSourceIncomplete, imageID, path)
		}
		return SpecSourceData{}, fmt.Errorf("读取出图单 %s: %w", path, err)
	}
	var doc specFileDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return SpecSourceData{}, fmt.Errorf("%w: 出图单 %s 不是合法 JSON: %v", ErrSourceIncomplete, path, err)
	}
	sections, err := DecodeSpecSections(firstNonEmpty(doc.Spec, doc.SpecJSON))
	if err != nil {
		return SpecSourceData{}, err
	}
	if doc.ImageID == "" {
		doc.ImageID = imageID
	}
	return SpecSourceData{
		ImageID:          doc.ImageID,
		Spec:             sections,
		PromptCompiled:   doc.PromptCompiled,
		NegativeFull:     doc.NegativeFull,
		NegativeBaseline: doc.NegativeBaseline,
		Palette:          doc.Palette,
		Post:             doc.Post,
		Ratio:            doc.Ratio,
		Mood:             doc.Mood,
		Story:            doc.Story,
		SourceSHA256:     doc.SourceImageSHA256,
		ImagePath:        doc.ImagePath,
	}, nil
}

// firstNonEmpty picks whichever spec key the record used. Both spellings are
// accepted because the pool column is called spec_json while the gene key set
// is flat; a hand-written record may use either.
func firstNonEmpty(values ...json.RawMessage) json.RawMessage {
	for _, value := range values {
		if len(strings.TrimSpace(string(value))) > 0 {
			return value
		}
	}
	return nil
}
