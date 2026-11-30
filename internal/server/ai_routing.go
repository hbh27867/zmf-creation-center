package server

import (
	"strings"

	"github.com/hbh27867/zmf-creation-center/client/internal/harnesses"
	"github.com/hbh27867/zmf-creation-center/client/internal/providers"
	"github.com/hbh27867/zmf-creation-center/client/internal/settings"
)

type aiRoute struct {
	Mode            string // "auto" | "site" | "provider" | "harness"
	Provider        settings.Provider
	Model           string
	Harness         harnesses.Status
	HarnessSubModel string
}

func isTextOrVisionPurpose(purpose string) bool {
	return purpose == "text" || purpose == "vision"
}

func resolveAIRoute(capability, overrideRef string) (aiRoute, error) {
	return resolveAIRouteForScene(capability, "", overrideRef)
}

func resolveAIRouteForScene(capability, scene, overrideRef string) (aiRoute, error) {
	st := settings.Get()
	ref := strings.TrimSpace(overrideRef)
	if ref == "" && scene != "" && capability != "vision" {
		if v := strings.TrimSpace(st.SceneModels[scene]); v != "" {
			ref = v
		}
	}
	if ref == "" {
		if capability == "vision" {
			ref = strings.TrimSpace(st.DefaultVisionModel)
		} else {
			ref = strings.TrimSpace(st.DefaultTextModel)
		}
	}
	if ref == "" {
		return aiRoute{Mode: "auto"}, nil
	}
	if strings.HasPrefix(ref, "site:") {
		return aiRoute{}, bad("ZMF 独立客户端已停用网站 AI 模型")
	}
	if hid, subModel, isHarness := harnesses.ParseRef(ref); isHarness {
		hst, ok := harnesses.Find(st.Harnesses, hid)
		if !ok {
			return aiRoute{}, bad("未找到所选本地 Harness：" + hid + "，请在「设置 → 本地 Harness」中检查配置")
		}
		if !hst.Detected {
			return aiRoute{}, bad("本机未检测到 " + hst.Name + "，请先安装或在「设置 → 本地 Harness」中指定可执行路径")
		}
		if !hst.Enabled {
			return aiRoute{}, bad(hst.Name + " 已停用，请在「设置 → 本地 Harness」中开启")
		}
		return aiRoute{
			Mode:            "harness",
			Harness:         hst,
			HarnessSubModel: subModel,
			Model:           firstStr(subModel, hst.Model, hst.ID),
		}, nil
	}
	pid, mid, ok := strings.Cut(ref, ":")
	if !ok || strings.TrimSpace(pid) == "" {
		return aiRoute{}, bad("模型标识格式无效：" + ref)
	}
	p, found := findProvider(strings.TrimSpace(pid))
	if !found || !p.Enabled {
		return aiRoute{}, bad("所选自定义接口不可用或已停用，请在「设置」中重新选择")
	}
	mid = strings.TrimSpace(mid)
	if mid == "" {
		if len(p.Models) == 0 {
			return aiRoute{}, bad("所选自定义接口尚未配置可用模型")
		}
		mid = p.Models[0].ID
	}
	return aiRoute{Mode: "provider", Provider: p, Model: mid}, nil
}

func findTextProviderFor(capability string) (settings.Provider, string, bool) {
	provs := settings.Get().Providers
	if capability == "vision" {
		for _, p := range provs {
			if !p.Enabled {
				continue
			}
			for _, m := range p.TextModels() {
				if m.CanVision || providers.LooksVision(m.ID) {
					return p, m.ID, true
				}
			}
		}
	}
	for _, p := range provs {
		if !p.Enabled {
			continue
		}
		if txts := p.TextModels(); len(txts) > 0 {
			return p, txts[0].ID, true
		}
	}
	return settings.Provider{}, "", false
}
