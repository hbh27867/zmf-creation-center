// Package telemetry retains the desktop client's legacy telemetry API.
// The standalone ZMF client disables it defensively: no method sends network
// requests, regardless of configuration or consent state.
package telemetry

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	maxQueueSize     = 64
	maxBatchSize     = 20
	maxRecentBatches = 5
	flushInterval    = 30 * time.Second
	heartbeatGap     = 6 * time.Hour
)

var allowedEvents = map[string]bool{
	"client_launch":         true,
	"client_heartbeat":      true,
	"client_tab_view":       true,
	"client_generate_done":  true,
	"client_feature_used":   true,
	"client_update_checked": true,
	"client_update_applied": true,
	"client_error":          true,
	"client_crash":          true,
}

var blockedPropSubstrings = []string{
	"password",
	"passwd",
	"token",
	"secret",
	"cookie",
	"auth",
	"prompt",
	"blackbox",
	"email",
	"phone",
	"apikey",
	"api_key",
	"path",
	"dir",
	"credential",
}

func isSensitivePropKey(k string) bool {
	low := strings.ToLower(strings.TrimSpace(k))
	for _, sub := range blockedPropSubstrings {
		if strings.Contains(low, sub) {
			return true
		}
	}
	return false
}

type eventPayload struct {
	Event      string         `json:"event"`
	Channel    string         `json:"channel"`
	DeviceType string         `json:"deviceType"`
	Props      map[string]any `json:"props,omitempty"`
}

type batchPayload struct {
	AnonymousID string         `json:"anonymousId"`
	SessionID   string         `json:"sessionId"`
	LinkAnon    bool           `json:"linkAnon,omitempty"`
	Events      []eventPayload `json:"events"`
}

// SentBatch is a sanitized record of a telemetry batch actually transmitted in
// this session, surfaced in Settings so users can inspect what was sent (#191).
type SentBatch struct {
	SentAt     string         `json:"sentAt"`
	EventCount int            `json:"eventCount"`
	Events     []eventPayload `json:"events"`
}

// InspectSnapshot describes the current telemetry state, allowlist, sensitive
// key filters, and recent batches sent in this session (#191).
type InspectSnapshot struct {
	Enabled         bool        `json:"enabled"`
	SessionID       string      `json:"sessionId,omitempty"`
	AllowedEvents   []string    `json:"allowedEvents"`
	BlockedKeywords []string    `json:"blockedKeywords"`
	RecentBatches   []SentBatch `json:"recentBatches"`
}

// Client buffers and flushes anonymous desktop usage events.
type Client struct {
	Version   string
	SessionID string
	HTTP      *http.Client
	Enabled   func() bool
	SiteBase  func() string
	AnonID    func() string
	Token     func() string

	mu           sync.Mutex
	queue        []eventPayload
	recent       []SentBatch
	notify       chan struct{}
	errMu        sync.Mutex
	errSeen      map[string]errDedupEntry
	errTierTimes map[string][]time.Time
	Now          func() time.Time
}

// New constructs a telemetry Client with a fresh random session ID.
func New(version string) *Client {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return &Client{
		Version:   strings.TrimPrefix(strings.TrimSpace(version), "v"),
		SessionID: "ds_" + hex.EncodeToString(b),
		HTTP:      &http.Client{Timeout: 10 * time.Second},
		notify:    make(chan struct{}, 1),
	}
}

func (c *Client) isEnabled() bool {
	return false
}

func (c *Client) sanitizeProps(event string, raw map[string]any) map[string]any {
	out := map[string]any{
		"appVersion": c.Version,
		"os":         runtime.GOOS,
		"arch":       runtime.GOARCH,
	}
	isErrEvent := event == "client_error" || event == "client_crash"
	for k, v := range raw {
		ck := strings.TrimSpace(k)
		if ck == "" || len(ck) > 40 || isSensitivePropKey(ck) {
			continue
		}
		switch val := v.(type) {
		case bool, int, int64, float64:
			out[ck] = val
		case string:
			s := strings.TrimSpace(val)
			limit := 80
			if isErrEvent {
				switch ck {
				case "message":
					limit = 220
					s = SanitizeErrorText(s)
				case "stack":
					limit = 600
					s = SanitizeStack(s)
				case "route", "location":
					limit = 120
					s = SanitizeErrorText(s)
				default:
					s = SanitizeErrorText(s)
				}
			}
			if utf8.RuneCountInString(s) > limit {
				s = string([]rune(s)[:limit])
			}
			out[ck] = s
		}
	}
	return out
}

// Track enqueues one allowlisted anonymous event. It never blocks.
func (c *Client) Track(event string, props map[string]any) {
	if !c.isEnabled() {
		return
	}
	ev := strings.TrimSpace(event)
	if !allowedEvents[ev] {
		return
	}
	item := eventPayload{
		Event:      ev,
		Channel:    "desktop_client",
		DeviceType: "desktop",
		Props:      c.sanitizeProps(ev, props),
	}
	c.mu.Lock()
	if len(c.queue) >= maxQueueSize {
		c.queue = c.queue[1:]
	}
	c.queue = append(c.queue, item)
	shouldFlush := len(c.queue) >= 8
	c.mu.Unlock()
	if shouldFlush {
		select {
		case c.notify <- struct{}{}:
		default:
		}
	}
}

func (c *Client) Start(ctx context.Context) {}

func (c *Client) Flush(ctx context.Context) {}

// Snapshot returns an auditable overview of telemetry state, allowlisted event
// names, sensitive-field filters, and recent batches transmitted this session (#191).
func (c *Client) Snapshot() InspectSnapshot {
	evList := make([]string, 0, len(allowedEvents))
	for k := range allowedEvents {
		evList = append(evList, k)
	}
	sort.Strings(evList)
	blocked := append([]string(nil), blockedPropSubstrings...)
	if c == nil {
		return InspectSnapshot{
			Enabled:         false,
			AllowedEvents:   evList,
			BlockedKeywords: blocked,
			RecentBatches:   []SentBatch{},
		}
	}
	en := c.isEnabled()
	c.mu.Lock()
	rec := append([]SentBatch(nil), c.recent...)
	c.mu.Unlock()
	if rec == nil {
		rec = []SentBatch{}
	}
	sid := ""
	if en {
		sid = c.SessionID
	}
	return InspectSnapshot{
		Enabled:         en,
		SessionID:       sid,
		AllowedEvents:   evList,
		BlockedKeywords: blocked,
		RecentBatches:   rec,
	}
}
