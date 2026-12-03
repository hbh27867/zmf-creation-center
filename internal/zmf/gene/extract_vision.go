package gene

// P3.5 optional vision path. It fills exactly the six fields the spec path
// cannot derive and leaves the other thirty untouched.
//
// Opt-in is hard: when cloud.allow_image_upload is false the call fails with
// ErrUploadNotAllowed (HTTP 403) before anything else happens, so no outbound
// request is made and no local image leaves the machine. That is why the flag
// is checked first, not after loading the card.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/director"
)

// VisionExtractorVersion is the provenance version of a vision-completed card.
const VisionExtractorVersion = "vision-v1"

// VisionExtractor completes the six visual fields of an existing card through
// the P3 cloud client. AllowImageUpload mirrors cloud.allow_image_upload.
type VisionExtractor struct {
	Store  *Store
	Client *director.Client
	// AllowImageUpload must be true for any call to proceed.
	AllowImageUpload bool
	// Model is persisted as extractor_model; defaults to the client's model.
	Model string
}

// HTTPStatus maps this package's errors onto the HTTP codes the API layer must
// return. It exists so tests can assert 403/422 without an HTTP round trip.
func HTTPStatus(err error) int {
	switch {
	case err == nil:
		return http.StatusOK
	case errors.Is(err, ErrUploadNotAllowed):
		return http.StatusForbidden
	case errors.Is(err, ErrExtractNotLiked),
		errors.Is(err, ErrSourceIncomplete),
		errors.Is(err, ErrInvalidArgument),
		errors.Is(err, ErrMetaInvalid),
		AsSchemaError(err) != nil:
		return http.StatusUnprocessableEntity
	case errors.Is(err, ErrGeneCardExists):
		return http.StatusConflict
	case errors.Is(err, ErrGeneCardNotFound):
		return http.StatusNotFound
	default:
		return http.StatusInternalServerError
	}
}

// ErrorCode is the stable machine code paired with HTTPStatus.
func ErrorCode(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrUploadNotAllowed):
		return CodeUploadNotAllowed
	case errors.Is(err, ErrExtractNotLiked):
		return CodeExtractNotLiked
	case errors.Is(err, ErrSourceIncomplete):
		return CodeSourceIncomplete
	case errors.Is(err, ErrGeneCardExists):
		return CodeCardExists
	default:
		if schemaErr := AsSchemaError(err); schemaErr != nil {
			return schemaErr.Code
		}
		return "GENE_INTERNAL"
	}
}

type visionPatch struct {
	FacePosition *string   `json:"face_position"`
	BgSplit      *string   `json:"bg_split"`
	Brightest    *string   `json:"brightest"`
	MotionLine   *string   `json:"motion_line"`
	Dof          *string   `json:"dof"`
	Fx           *[]string `json:"fx"`
}

// ExtractWithVision fills the six visual fields of an existing card.
//
// It never creates a card: the spec path must have run first. The thirty
// derived fields are copied back verbatim, so a buggy model answer cannot
// rewrite the generation intent.
func (v *VisionExtractor) ExtractWithVision(ctx context.Context, imageID string) (GeneCard, GeneMeta, error) {
	if !v.AllowImageUpload {
		return GeneCard{}, GeneMeta{}, ErrUploadNotAllowed
	}
	imageID = strings.TrimSpace(imageID)
	if imageID == "" {
		return GeneCard{}, GeneMeta{}, fmt.Errorf("%w: imageID 为空", ErrInvalidArgument)
	}
	if v.Client == nil {
		return GeneCard{}, GeneMeta{}, fmt.Errorf("%w: 视觉模式未配置云端客户端", ErrInvalidArgument)
	}
	geneID := GeneIDForImage(imageID)
	card, meta, err := v.Store.Get(geneID)
	if err != nil {
		return GeneCard{}, GeneMeta{}, err
	}

	answer, err := v.Client.Chat(ctx, visionSystemPrompt, visionUserPrompt(imageID, card))
	if err != nil {
		return GeneCard{}, GeneMeta{}, err
	}
	patch, err := parseVisionPatch(answer)
	if err != nil {
		return GeneCard{}, GeneMeta{}, err
	}

	// Only the six fields are written; the other thirty stay as extracted.
	card.FacePosition = *patch.FacePosition
	card.BgSplit = *patch.BgSplit
	card.Brightest = *patch.Brightest
	card.MotionLine = *patch.MotionLine
	card.Dof = *patch.Dof
	card.Fx = cloneStrings(*patch.Fx)
	if err := card.Validate(); err != nil {
		return GeneCard{}, GeneMeta{}, err
	}

	model := strings.TrimSpace(v.Model)
	if model == "" {
		model = v.Client.Model()
	}
	if err := v.Store.applyVision(geneID, card, model); err != nil {
		return GeneCard{}, GeneMeta{}, err
	}
	meta.ExtractorModel = model
	meta.ExtractorVersion = VisionExtractorVersion
	meta.ReanalysisNeeded = false
	return card, meta, nil
}

const visionSystemPrompt = "你是 ZMF 的图片视觉分析师。只回答 JSON 对象，不要解释、不要 Markdown。"

// visionUserPrompt asks for the six fields only. The derived card values are
// included as context so the model does not contradict the generation record;
// they are never part of the answer.
func visionUserPrompt(imageID string, card GeneCard) string {
	return fmt.Sprintf(
		"图 %s 的出图单已给出：主体=%s，景别=%s，构图=%s，背景=%s，光型=%s。\n"+
			"请只看成像结果，补全这 6 个字段并只输出 JSON：\n"+
			`{"face_position":"脸部在画面中的位置","bg_split":"背景明暗/层次分布",`+
			`"brightest":"画面最亮处","motion_line":"运动线方向，没有则 none",`+
			`"dof":"景深，如 shallow/medium/deep","fx":["画面特效"]}`,
		imageID, card.SubjectType, card.Shot, card.Composition, card.BgType, card.KeyFamily,
	)
}

// parseVisionPatch rejects anything that is not exactly the six-key object.
// A missing key, an unknown key, a non-string value or an empty string all
// fail, so a truncated model answer cannot half-update a card.
func parseVisionPatch(answer string) (visionPatch, error) {
	trimmed := strings.TrimSpace(answer)
	if start, end := strings.Index(trimmed, "{"), strings.LastIndex(trimmed, "}"); start >= 0 && end > start {
		trimmed = trimmed[start : end+1]
	}
	decoder := json.NewDecoder(bytes.NewReader([]byte(trimmed)))
	decoder.DisallowUnknownFields()
	var patch visionPatch
	if err := decoder.Decode(&patch); err != nil {
		return visionPatch{}, fmt.Errorf("gene: 视觉补全结果不是合法 JSON: %v", err)
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return visionPatch{}, errors.New("gene: 视觉补全结果含多余内容")
	}
	if patch.FacePosition == nil || patch.BgSplit == nil || patch.Brightest == nil ||
		patch.MotionLine == nil || patch.Dof == nil || patch.Fx == nil {
		return visionPatch{}, errors.New("gene: 视觉补全结果缺少字段")
	}
	for name, value := range map[string]string{
		"face_position": *patch.FacePosition,
		"bg_split":      *patch.BgSplit,
		"brightest":     *patch.Brightest,
		"motion_line":   *patch.MotionLine,
		"dof":           *patch.Dof,
	} {
		if strings.TrimSpace(value) == "" {
			return visionPatch{}, fmt.Errorf("gene: 视觉补全字段 %s 为空", name)
		}
	}
	return patch, nil
}

// applyVision rewrites the card body and clears the reanalysis flag in one
// transaction. The card body is validated before this is called.
func (s *Store) applyVision(geneID string, card GeneCard, model string) error {
	cardJSON, err := card.ToJSON()
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.sql.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.Exec(`UPDATE zmf_gene_cards SET card_json = ? WHERE gene_id = ?`, string(cardJSON), geneID)
	if err != nil {
		return fmt.Errorf("update gene card: %w", err)
	}
	if affected, err := result.RowsAffected(); err != nil {
		return err
	} else if affected == 0 {
		return ErrGeneCardNotFound
	}
	if _, err := tx.Exec(
		`UPDATE zmf_gene_meta
		    SET extractor_model = ?, extractor_version = ?, reanalysis_needed = 0
		  WHERE gene_id = ?`, model, VisionExtractorVersion, geneID,
	); err != nil {
		return fmt.Errorf("update gene meta: %w", err)
	}
	return tx.Commit()
}
