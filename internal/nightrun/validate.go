package nightrun

import (
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
)

const (
	DefaultBudget = 75
	HardBudget    = 360
	MinDiskFree   = int64(5) * 1024 * 1024 * 1024
)

func validSHA256(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func validatePlanInput(request CreatePlanRequest) error {
	budget := request.Budget
	if budget == 0 {
		budget = DefaultBudget
	}
	if request.QuotaUnit != "" && !request.QuotaUnit.Valid() {
		return Invalid("INVALID_QUOTA_UNIT", "quota_unit 必须是 image 或 group")
	}
	limit := HardBudget
	if request.QuotaUnit == QuotaUnitImage {
		limit = 406
	}
	if budget < 1 || budget > limit {
		return Invalid("BUDGET_LIMIT", "预算必须是 1–360 组的整数")
	}
	if request.WorkflowSHA256 != "" && !validSHA256(request.WorkflowSHA256) {
		return Invalid("INVALID_WORKFLOW_HASH", "workflow_sha256 必须是 SHA-256")
	}
	if len(request.Items) == 0 {
		return Invalid("EMPTY_PLAN", "计划至少包含一个项目")
	}
	if len(request.Items) > HardBudget {
		return Invalid("BUDGET_LIMIT", "计划项目数超过硬上限")
	}
	return validateItems(request.Items, budget)
}

func validateItems(inputs []ItemInput, budget int) error {
	ids := make(map[string]bool, len(inputs))
	decisions := make(map[string]bool, len(inputs))
	total := 0
	for index, input := range inputs {
		field := fmt.Sprintf("items[%d]", index)
		for name, value := range map[string]string{
			"series_id": input.SeriesID, "slot_id": input.SlotID, "decision_id": input.DecisionID,
		} {
			if err := validateID(value, field+"."+name); err != nil {
				return err
			}
		}
		if input.Quota < 1 {
			return Invalid("INVALID_QUOTA", field+".quota 必须大于 0")
		}
		if input.Seed < 0 {
			return Invalid("INVALID_SEED", field+".seed 不能为负数")
		}
		if !validSHA256(input.SpecHash) {
			return Invalid("INVALID_SPEC_HASH", field+".spec_hash 必须是 SHA-256")
		}
		key := input.SeriesID + "\x00" + input.SlotID + "\x00" + input.DecisionID
		if decisions[key] {
			return Invalid("DUPLICATE_DECISION", field+".decision_id 在同一槽位重复")
		}
		decisions[key] = true
		if input.ID != "" {
			if err := validateID(input.ID, field+".id"); err != nil {
				return err
			}
			if ids[input.ID] {
				return Invalid("DUPLICATE_ITEM", field+".id 重复")
			}
			ids[input.ID] = true
		}
		if err := validateGenerate(input.GenerateRequest, field); err != nil {
			return err
		}
		total += input.Quota
	}
	if total > HardBudget {
		return Invalid("BUDGET_LIMIT", "无人值守计划总配额不能超过 360 组")
	}
	if total > budget {
		return Invalid("BUDGET_LIMIT", "总配额超过计划预算")
	}
	return nil
}

func validateGenerate(request GenerateRequest, field string) error {
	if len(request.Items) != 1 {
		return Invalid("INVALID_GENERATE_REQUEST", field+".generate_request.items 必须恰好包含一个主题")
	}
	if request.DirectPrompt || strings.TrimSpace(request.Prompt) != "" {
		return Invalid("PROMPT_BYPASS", "夜跑禁止 prompt/directPrompt 旁路")
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(request.ModelRef)), "site:") {
		return Invalid("REMOTE_MODEL_DISABLED", "夜跑只允许本地生成")
	}
	if request.Seed < 0 {
		return Invalid("INVALID_SEED", field+".generate_request.seed 不能为负数")
	}
	if strings.TrimSpace(request.ComfyURL) != "" {
		if _, err := validateLocalURL(request.ComfyURL); err != nil {
			return Invalid("INVALID_COMFY_URL", "comfyUrl 必须是本机回环地址")
		}
	}
	if err := rejectSensitive(request.Items, field); err != nil {
		return err
	}
	if err := rejectSensitive(request.Spec, field); err != nil {
		return err
	}
	if err := rejectSensitive(request.Catalog, field); err != nil {
		return err
	}
	return nil
}

func rejectSensitive(value any, field string) error {
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			low := strings.ToLower(strings.ReplaceAll(key, "-", "_"))
			switch low {
			case "authorization", "api_key", "apikey", "access_token", "refresh_token", "password", "secret", "headers", "x_handdraw_token":
				return Invalid("SENSITIVE_INPUT", field+" 禁止包含凭据或请求头")
			}
			if err := rejectSensitive(child, field); err != nil {
				return err
			}
		}
	case []any:
		for _, child := range typed {
			if err := rejectSensitive(child, field); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateLocalURL(raw string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", fmt.Errorf("invalid local URL")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", fmt.Errorf("invalid local URL scheme")
	}
	host := strings.ToLower(parsed.Hostname())
	if host != "localhost" && host != "127.0.0.1" && host != "::1" {
		return "", fmt.Errorf("local URL must use loopback")
	}
	if strings.Contains(parsed.Path, "..") {
		return "", fmt.Errorf("invalid local URL path")
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	parsed.RawPath = ""
	return strings.TrimRight(parsed.String(), "/"), nil
}
