package gene

// P3.5 default extraction path: build a 36-key gene card from the image's own
// generation record (spec_json + compiled render line + negative_full + batch
// ratio + director mood/story). This path never touches the cloud and never
// uploads an image; that is the core promise of the stage.
//
// The generation record is reached through the SpecSource port. The gene
// package deliberately does not open the pool / spec / director stores itself:
// P6 wires one adapter, tests inject a fake. Everything in this file works on
// the port's data only.
//
// Six fields describe what actually landed on the canvas (face position,
// background split, brightest area, motion line, depth of field, effects).
// They cannot be read off a generation order, so they get conservative
// defaults and the card is flagged reanalysis_needed=1. Vision mode is the
// only way to fill them for real.

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ExtractorVersion is the provenance version written by the spec path. A bump
// makes older cards stale (see Store.MarkStaleVersions) without rewriting them.
const ExtractorVersion = "spec-v1"

// Conservative defaults for the six fields that a generation order cannot
// describe. They are intentionally neutral: a wrong but plausible value would
// silently poison compatibility checks, an obviously neutral one cannot.
const (
	DefaultFacePosition = "center"
	DefaultBgSplit      = "single"
	DefaultBrightest    = "key_light"
	DefaultMotionLine   = "none"
	DefaultDof          = "medium"
)

// DefaultFx is empty on purpose: inventing an effect that was never rendered is
// worse than admitting the card does not know.
var DefaultFx = []string{}

// Extraction errors. ErrSourceIncomplete means the generation record lacks a
// field the mapping needs; the card is discarded whole, never half written.
var (
	ErrSourceIncomplete = errors.New("gene: 出图单信息不完整，无法提取基因卡")
	ErrExtractNotLiked  = errors.New("gene: 这张图还没有被喜欢，不能提取基因卡")
	ErrUploadNotAllowed = errors.New("gene: 未开启图片上传，视觉补全不可用")
)

// Error codes fixed by this stage (the P3.5 spec names extract_not_liked; the
// other two follow the same snake_case style).
const (
	CodeExtractNotLiked  = "extract_not_liked"
	CodeUploadNotAllowed = "upload_not_allowed"
	CodeSourceIncomplete = "gene_source_incomplete"
)

// SpecSections is the slice of spec_json the mapping reads. Field names are the
// gene keys so an adapter can decode a spec that already uses them, and a fake
// can fill them by hand. Grouping follows the spec's source table:
//
//	subject segment:  SubjectType, SubjectPosition, Shot, Pose, Expression, Gaze
//	person segment:   HairStyle, HairColor, Makeup, OrnamentHead, OrnamentFace
//	costume segment:  CostumeOuter, CostumeInner, CostumeColorMain,
//	                  CostumeColorAccent, Accessory, FabricTexture
//	environment:      BgType, BgLayers, AllowedElements
//	lighting:         KeyFamily, KeyLight, RimLight, FillLight
//	framing:          Composition, FocalLength
type SpecSections struct {
	SubjectType     string `json:"subject_type"`
	SubjectPosition string `json:"subject_position"`
	Shot            string `json:"shot"`
	Pose            string `json:"pose"`
	Expression      string `json:"expression"`
	Gaze            string `json:"gaze"`

	HairStyle    string   `json:"hair_style"`
	HairColor    string   `json:"hair_color"`
	Makeup       string   `json:"makeup"`
	OrnamentHead []string `json:"ornament_head"`
	OrnamentFace []string `json:"ornament_face"`

	CostumeOuter       string   `json:"costume_outer"`
	CostumeInner       string   `json:"costume_inner"`
	CostumeColorMain   string   `json:"costume_color_main"`
	CostumeColorAccent string   `json:"costume_color_accent"`
	Accessory          []string `json:"accessory"`
	FabricTexture      string   `json:"fabric_texture"`

	BgType          string   `json:"bg_type"`
	BgLayers        []string `json:"bg_layers"`
	AllowedElements []string `json:"allowed_elements"`

	KeyFamily string `json:"key_family"`
	KeyLight  string `json:"key_light"`
	RimLight  string `json:"rim_light"`
	FillLight string `json:"fill_light"`

	Composition string `json:"composition"`
	FocalLength string `json:"focal_length"`
}

// SpecSourceData is one image's complete generation record as handed over by
// the injected adapter.
type SpecSourceData struct {
	ImageID        string
	Spec           SpecSections
	PromptCompiled string // compiled render line
	NegativeFull   string // full negative prompt (baseline + card-specific)
	// NegativeBaseline is the frozen common baseline inside NegativeFull. The
	// card only stores the difference, per the schema rule that negative_extra
	// never repeats the common 22 baseline entries.
	NegativeBaseline []string
	Palette          []string // compiled HEX list, fallback for costume colours
	Post             string   // compiled post-processing note (no card slot)
	Ratio            string   // batch aspect ratio
	Mood             string   // director plan
	Story            string   // director plan
	SourceSHA256     string   // sha256 of the source image bytes
	// ImagePath is where the image file itself lives, when the record knows.
	// It is not part of the card; the review undo path uses it to find the
	// same-named sidecar.
	ImagePath string
}

// SpecSource is the read port. LoadSpecSource returns the record for one
// image_id; a missing image must return an error, not an empty record.
type SpecSource interface {
	LoadSpecSource(imageID string) (SpecSourceData, error)
}

// Extractor turns generation records into gene cards.
type Extractor struct {
	Store  *Store
	Source SpecSource
	// Now is injectable for deterministic tests; nil means time.Now.
	Now func() time.Time
}

// NewExtractor wires an extractor to a store and a source port.
func NewExtractor(store *Store, source SpecSource) *Extractor {
	return &Extractor{Store: store, Source: source, Now: time.Now}
}

// ExtractFromSpec builds, validates and stores one card.
//
// Order matters: the source is checked, then the SHA-256 cache is consulted,
// then the card is built and validated, and only a fully valid card is handed
// to Store.Put. A validation failure therefore leaves the database untouched.
func (e *Extractor) ExtractFromSpec(imageID string) (GeneCard, GeneMeta, error) {
	imageID = strings.TrimSpace(imageID)
	if imageID == "" {
		return GeneCard{}, GeneMeta{}, fmt.Errorf("%w: imageID 为空", ErrInvalidArgument)
	}
	if e.Source == nil {
		return GeneCard{}, GeneMeta{}, fmt.Errorf("%w: 未注入出图单来源", ErrInvalidArgument)
	}
	data, err := e.Source.LoadSpecSource(imageID)
	if err != nil {
		return GeneCard{}, GeneMeta{}, err
	}
	if strings.TrimSpace(data.ImageID) == "" {
		data.ImageID = imageID
	}
	if err := data.check(); err != nil {
		return GeneCard{}, GeneMeta{}, err
	}
	return e.extractFromData(data)
}

// extractFromData is the shared body of the spec path: SHA-256 reuse, build,
// validate, store. The queue calls it with an already loaded record so a batch
// does not read the same record twice.
func (e *Extractor) extractFromData(data SpecSourceData) (GeneCard, GeneMeta, error) {
	// Same source bytes already extracted under another image id: reuse the
	// original card instead of creating a duplicate.
	if data.SourceSHA256 != "" {
		if card, meta, err := e.Store.findBySourceSHA(data.SourceSHA256); err == nil {
			return card, meta, nil
		} else if !errors.Is(err, ErrGeneCardNotFound) {
			return GeneCard{}, GeneMeta{}, err
		}
	}

	card := buildCardFromSource(data)
	if err := card.Validate(); err != nil {
		return GeneCard{}, GeneMeta{}, err
	}

	geneID := GeneIDForImage(data.ImageID)
	meta := GeneMeta{
		GeneID:            geneID,
		DerivedFrom:       "spec_json",
		ExtractorVersion:  ExtractorVersion,
		SourceImageSHA256: data.SourceSHA256,
		ReanalysisNeeded:  true,
		CreatedAt:         e.now(),
	}
	if err := e.Store.Put(data.ImageID, card, meta); err != nil {
		if errors.Is(err, ErrGeneCardExists) {
			// Idempotent re-extraction of the same image: return what is stored.
			return e.Store.Get(geneID)
		}
		return GeneCard{}, GeneMeta{}, err
	}
	return card, meta, nil
}

func (e *Extractor) now() time.Time {
	clock := e.Now
	if clock == nil {
		clock = time.Now
	}
	return clock().UTC()
}

// check enforces the minimum record the mapping needs. Anything missing means
// the card would be a guess, which is exactly what this stage refuses to store.
func (d SpecSourceData) check() error {
	missing := make([]string, 0, 10)
	need := func(ok bool, name string) {
		if !ok {
			missing = append(missing, name)
		}
	}
	need(strings.TrimSpace(d.ImageID) != "", "image_id")
	need(strings.TrimSpace(d.SourceSHA256) != "", "source_image_sha256")
	need(strings.TrimSpace(d.Ratio) != "", "ratio")
	need(strings.TrimSpace(d.PromptCompiled) != "", "prompt_compiled")
	need(strings.TrimSpace(d.Mood) != "", "mood")
	need(strings.TrimSpace(d.Story) != "", "story_short")
	need(strings.TrimSpace(d.Spec.SubjectType) != "", "subject_type")
	need(strings.TrimSpace(d.Spec.Shot) != "", "shot")
	need(strings.TrimSpace(d.Spec.Composition) != "", "composition")
	need(strings.TrimSpace(d.NegativeFull) != "", "negative_full")
	need(len(d.NegativeBaseline) > 0, "negative_baseline")
	if len(missing) > 0 {
		return fmt.Errorf("%w: 缺少 %s", ErrSourceIncomplete, strings.Join(missing, ", "))
	}
	return nil
}

// buildCardFromSource is the field source mapping table, one line per key. The
// comment on each line names the source so the mapping stays auditable.
func buildCardFromSource(d SpecSourceData) GeneCard {
	main := strings.TrimSpace(d.Spec.CostumeColorMain)
	accent := strings.TrimSpace(d.Spec.CostumeColorAccent)
	// palette is the compiled HEX list; it only fills colours the spec left out.
	if main == "" && len(d.Palette) > 0 {
		main = strings.TrimSpace(d.Palette[0])
	}
	if accent == "" && len(d.Palette) > 1 {
		accent = strings.TrimSpace(d.Palette[1])
	}

	return GeneCard{
		// subject segment (6)
		SubjectType:     d.Spec.SubjectType,
		SubjectPosition: d.Spec.SubjectPosition,
		Shot:            d.Spec.Shot,
		FacePosition:    DefaultFacePosition, // not derivable
		Pose:            d.Spec.Pose,
		Expression:      d.Spec.Expression,
		Gaze:            d.Spec.Gaze,

		// person segment (5)
		HairStyle:    d.Spec.HairStyle,
		HairColor:    d.Spec.HairColor,
		Makeup:       d.Spec.Makeup,
		OrnamentHead: cloneStrings(d.Spec.OrnamentHead),
		OrnamentFace: cloneStrings(d.Spec.OrnamentFace),

		// costume segment (6)
		CostumeOuter:       d.Spec.CostumeOuter,
		CostumeInner:       d.Spec.CostumeInner,
		CostumeColorMain:   main,
		CostumeColorAccent: accent,
		Accessory:          cloneStrings(d.Spec.Accessory),
		FabricTexture:      d.Spec.FabricTexture,

		// environment segment (3)
		BgType:    d.Spec.BgType,
		BgLayers:  cloneStrings(d.Spec.BgLayers),
		BgSplit:   DefaultBgSplit, // not derivable
		KeyFamily: d.Spec.KeyFamily,
		KeyLight:  d.Spec.KeyLight,
		RimLight:  d.Spec.RimLight,
		FillLight: d.Spec.FillLight,
		Brightest: DefaultBrightest, // not derivable
		Fx:        cloneStrings(DefaultFx),

		// framing segment (2 + ratio)
		Composition: d.Spec.Composition,
		FocalLength: d.Spec.FocalLength,
		Dof:         DefaultDof,        // not derivable
		MotionLine:  DefaultMotionLine, // not derivable
		Ratio:       d.Ratio,

		// narrative (2 + negative_extra)
		Mood:            d.Mood,
		StoryShort:      d.Story,
		AllowedElements: cloneStrings(d.Spec.AllowedElements),
		NegativeExtra:   negativeExtras(d.NegativeFull, d.NegativeBaseline),
	}
}

// negativeExtras subtracts the frozen common baseline from negative_full. The
// card keeps only card-specific entries, in source order, de-duplicated.
func negativeExtras(full string, baseline []string) []string {
	base := make(map[string]struct{}, len(baseline))
	for _, entry := range baseline {
		if key := strings.ToLower(strings.TrimSpace(entry)); key != "" {
			base[key] = struct{}{}
		}
	}
	out := make([]string, 0, 4)
	seen := make(map[string]struct{}, 4)
	for _, part := range strings.FieldsFunc(full, func(r rune) bool { return r == ',' || r == '，' }) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		key := strings.ToLower(part)
		if _, ok := base[key]; ok {
			continue
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, part)
	}
	return out
}

func cloneStrings(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}

// DecodeSpecSections decodes a spec_json body into SpecSections. It exists so
// the P6 adapter does not have to duplicate the key names; unknown keys are
// ignored because a spec may carry much more than the mapping reads.
func DecodeSpecSections(raw []byte) (SpecSections, error) {
	var sections SpecSections
	if len(raw) == 0 {
		return sections, nil
	}
	if err := json.Unmarshal(raw, &sections); err != nil {
		return SpecSections{}, fmt.Errorf("%w: spec_json 解析失败: %v", ErrSourceIncomplete, err)
	}
	return sections, nil
}

// findBySourceSHA returns the oldest card carrying this source hash. It is the
// cache behind "same sha256, no second extraction".
func (s *Store) findBySourceSHA(sha string) (GeneCard, GeneMeta, error) {
	sha = strings.TrimSpace(sha)
	if sha == "" {
		return GeneCard{}, GeneMeta{}, ErrGeneCardNotFound
	}
	var geneID string
	err := s.sql.QueryRow(
		`SELECT gene_id FROM zmf_gene_meta
		  WHERE source_image_sha256 = ?
		  ORDER BY created_at ASC, gene_id ASC
		  LIMIT 1`, sha,
	).Scan(&geneID)
	if errors.Is(err, sql.ErrNoRows) {
		return GeneCard{}, GeneMeta{}, ErrGeneCardNotFound
	}
	if err != nil {
		return GeneCard{}, GeneMeta{}, err
	}
	return s.Get(geneID)
}

// MarkStaleVersions flags every card produced by a different spec extractor
// version as needing reanalysis. Cards already marked are left alone, so
// repeated batch runs never inflate the count. Vision cards are never
// downgraded by a spec-version bump: they are the higher-fidelity record.
func (s *Store) MarkStaleVersions(current string) (int, error) {
	current = strings.TrimSpace(current)
	if current == "" {
		return 0, fmt.Errorf("%w: 版本号为空", ErrInvalidArgument)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	result, err := s.sql.Exec(
		`UPDATE zmf_gene_meta
		    SET reanalysis_needed = 1
		  WHERE reanalysis_needed = 0
		    AND COALESCE(extractor_version, '') <> ''
		    AND extractor_version <> ?
		    AND extractor_version NOT LIKE 'vision-%'`, current,
	)
	if err != nil {
		return 0, fmt.Errorf("mark stale gene versions: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, err
	}
	return int(affected), nil
}
