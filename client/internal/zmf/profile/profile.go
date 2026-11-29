package profile

import (
	"embed"
	"encoding/json"
	"fmt"
)

//go:embed assets/*.json
var assets embed.FS

const DefaultID = "zmf-mj45-v2-local"

type Target struct {
	Node     string `json:"node"`
	Field    string `json:"field"`
	Optional bool   `json:"optional,omitempty"`
	Pass     string `json:"pass,omitempty"`
}

type SizeTarget struct {
	Node        string `json:"node"`
	WidthField  string `json:"widthField"`
	HeightField string `json:"heightField"`
}

type OutputLabel struct {
	Node string `json:"node"`
	Pass string `json:"pass"`
}

type Binding struct {
	Positive       Target        `json:"positive"`
	Negative       Target        `json:"negative"`
	Seeds          []Target      `json:"seeds"`
	Size           *SizeTarget   `json:"size,omitempty"`
	FilenamePrefix []Target      `json:"filenamePrefix,omitempty"`
	Outputs        []OutputLabel `json:"outputs,omitempty"`
	NativePixels   int           `json:"nativePixels"`
}

type Source struct {
	OriginalSHA256 string `json:"originalSha256"`
	APISHA256      string `json:"apiSha256"`
	ExportedBy     string `json:"exportedBy"`
}

type Profile struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Default  bool   `json:"default"`
	Workflow string `json:"workflow"`
	Binding  string `json:"binding"`
	Source   Source `json:"source"`
}

func Default() (Profile, Binding, []byte, error) {
	var p Profile
	raw, err := assets.ReadFile("assets/default-profile.json")
	if err != nil {
		return p, Binding{}, nil, err
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return p, Binding{}, nil, err
	}
	if !p.Default || p.ID != DefaultID {
		return p, Binding{}, nil, fmt.Errorf("默认 profile 合同无效")
	}
	var b Binding
	raw, err = assets.ReadFile("assets/" + p.Binding)
	if err != nil {
		return p, b, nil, err
	}
	if err := json.Unmarshal(raw, &b); err != nil {
		return p, b, nil, err
	}
	workflow, err := assets.ReadFile("assets/" + p.Workflow)
	return p, b, workflow, err
}
