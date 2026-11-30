// Package zmfseries contains the world/series business rules. Persistence is
// abstracted by Repository so the SQLite adapter can be integrated separately.
package zmfseries

import "time"

const (
	SeriesStatusActive   = "active"
	SeriesStatusArchived = "archived"
	SeriesStatusDraft    = "draft"

	VerdictSelected = "selected"
	VerdictBackup   = "backup"
	VerdictRejected = "rejected"
	VerdictNull     = "null"

	CheckPass = "pass"
	CheckFail = "fail"

	RiskMotion           = "motion_risk"
	RiskSeries           = "series_mismatch"
	OrientationLandscape = "landscape"
	OrientationPortrait  = "portrait"

	DecisionFilled   = "filled"
	DecisionTopping  = "topping"
	DecisionFilling  = "filling"
	DecisionFixSpec  = "fix_spec"
	DecisionRedesign = "redesign"
	DecisionRelock   = "relock"

	BudgetRolePrimary   = "primary"
	BudgetRoleSecondary = "secondary"
)

// Series holds the locks shared by all fifteen slots.
type Series struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	Brief         string    `json:"brief"`
	StyleID       string    `json:"style_id"`
	ColorID       string    `json:"color_id"`
	LampID        string    `json:"lamp_id"`
	LampLock      []string  `json:"lamp_lock,omitempty"`
	SceneFamilies []string  `json:"scene_families"`
	CostumeRule   string    `json:"costume_rule"`
	RefImagePath  string    `json:"ref_image_path"`
	Status        string    `json:"status"`
	BudgetRole    string    `json:"budget_role,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// ShotSlot is one four-second shot in the sixty-second series.
type ShotSlot struct {
	ID             string         `json:"id"`
	SeriesID       string         `json:"series_id"`
	SlotNo         int            `json:"slot_no"`
	Role           string         `json:"role"`
	Scene          string         `json:"scene,omitempty"`
	CompositionID  string         `json:"composition_id,omitempty"`
	CameraMove     string         `json:"camera_move"`
	MotionElements []string       `json:"motion_elements"`
	Constraints    map[string]any `json:"constraints"`
	PrimaryImageID string         `json:"primary_image_id,omitempty"`
	Decision       string         `json:"decision,omitempty"`
	UpdatedAt      time.Time      `json:"updated_at"`
}

// SlotTemplate is the data contract for a default shot. The on-disk template is
// owned by the data agent; the service uses the same structure for its fallback.
type SlotTemplate struct {
	SlotNo         int            `json:"slot_no"`
	Role           string         `json:"role"`
	CameraMove     string         `json:"camera_move"`
	MotionElements []string       `json:"motion_elements"`
	Constraints    map[string]any `json:"constraints"`
}

// DimensionReview is one of the five consistency or five motion checks.
type DimensionReview struct {
	Key    string `json:"key"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

// DimensionResult is the persisted form of a nine-dimension review item.
type DimensionResult struct {
	Key    string `json:"key"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

// CheckResult is the aggregate used by the existing series_check/motion_check
// columns. A nil/empty slice is unreviewed, not pass.
type CheckResult struct {
	Status string            `json:"status"`
	Reason string            `json:"reason,omitempty"`
	Items  []DimensionResult `json:"items,omitempty"`
}

// SlotCandidate belongs to exactly one slot. Null is an explicit verdict and is
// excluded from every quota/rate denominator.
type SlotCandidate struct {
	ID            string      `json:"id"`
	SlotID        string      `json:"slot_id"`
	ImageID       string      `json:"image_id"`
	Verdict       string      `json:"verdict"`
	TriagePass    bool        `json:"triage_pass"`
	NullNote      string      `json:"null_note,omitempty"`
	RejectReasons []string    `json:"reject_reasons,omitempty"`
	SeriesCheck   CheckResult `json:"series_check"`
	MotionCheck   CheckResult `json:"motion_check"`
	Risk          string      `json:"risk,omitempty"`
	Scope         string      `json:"scope"`
	Orientation   string      `json:"orientation"`
	BatchID       string      `json:"batch_id"`
	File          string      `json:"file,omitempty"`
	ImageSHA256   string      `json:"image_sha256,omitempty"`
	Rank          int         `json:"rank"`
	CreatedAt     time.Time   `json:"created_at"`
	UpdatedAt     time.Time   `json:"updated_at"`
}

// Variant stores a landscape or portrait WallpaperSpec. A planned portrait
// variant does not claim that an image has been generated.
type Variant struct {
	ID               string         `json:"id"`
	SeriesID         string         `json:"series_id"`
	SlotID           string         `json:"slot_id"`
	ImageID          string         `json:"image_id"`
	Orientation      string         `json:"orientation"`
	Spec             map[string]any `json:"spec"`
	GeneratedImageID string         `json:"generated_image_id,omitempty"`
	Verdict          string         `json:"verdict,omitempty"`
	Status           string         `json:"status"`
	CreatedAt        time.Time      `json:"created_at"`
	UpdatedAt        time.Time      `json:"updated_at"`
}

// Publish is a manually entered platform publication and its feedback metrics.
type Publish struct {
	ID             string    `json:"id"`
	SeriesID       string    `json:"series_id"`
	Platform       string    `json:"platform"`
	PublishedAt    time.Time `json:"published_at"`
	VideoPath      string    `json:"video_path"`
	Views          int64     `json:"views"`
	CompletionRate float64   `json:"completion_rate"`
	Likes          int64     `json:"likes"`
	DMs            int64     `json:"dms"`
	Sales          int64     `json:"sales"`
	Note           string    `json:"note,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// PublishTotals is the four-platform aggregate for one series or all series.
type PublishTotals struct {
	Records        int     `json:"records"`
	Views          int64   `json:"views"`
	Likes          int64   `json:"likes"`
	DMs            int64   `json:"dms"`
	Sales          int64   `json:"sales"`
	CompletionRate float64 `json:"completion_rate"`
}

// SeriesSummary is the assembly/publish overview used by today's dashboard.
type SeriesSummary struct {
	Series          Series        `json:"series"`
	TotalSlots      int           `json:"total_slots"`
	FilledSlots     int           `json:"filled_slots"`
	FillRate        float64       `json:"fill_rate"`
	PendingReview   int           `json:"pending_review"`
	SelectedImages  int           `json:"selected_images"`
	MotionPassRate  float64       `json:"motion_pass_rate"`
	PendingPortrait int           `json:"pending_portrait"`
	ReadyForMotion  int           `json:"ready_for_motion"`
	Publish         PublishTotals `json:"publish"`
}

// TodaySummary is deliberately limited to data owned by this domain. Night-run
// and H3 status can be merged by the integrator without changing this contract.
type TodaySummary struct {
	Date              string          `json:"date"`
	ActiveSeries      int             `json:"active_series"`
	TotalSlots        int             `json:"total_slots"`
	FilledSlots       int             `json:"filled_slots"`
	FillRate          float64         `json:"fill_rate"`
	PendingReview     int             `json:"pending_review"`
	PendingPortrait   int             `json:"pending_portrait"`
	PendingProbe      int             `json:"pending_probe"`
	PendingCohorts    map[string]int  `json:"pending_cohorts"`
	ReadyForMotion    int             `json:"ready_for_motion"`
	TodayPublications int             `json:"today_publications"`
	Publish           PublishTotals   `json:"publish"`
	Series            []SeriesSummary `json:"series"`
}
