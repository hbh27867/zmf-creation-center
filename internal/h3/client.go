package h3

import "context"

// Client is the external H3 boundary. Query never submits work. Download writes
// only to the caller-provided local destination.
type Client interface {
	Submit(ctx context.Context, req Request) (TaskResult, error)
	Query(ctx context.Context, taskID string) (TaskResult, error)
	Download(ctx context.Context, rawURL, destination string) error
}
