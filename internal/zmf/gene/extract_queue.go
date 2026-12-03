package gene

// P3.5 extraction queue. A liked image is enqueued, a batch extracts the
// pending rows in enqueue order, and a failed row is recorded with its reason
// instead of aborting the batch. Running the same batch twice writes nothing
// new: statuses are terminal and counts are derived from the rows, not from a
// running counter.

import (
	"fmt"
	"strings"
	"sync"
)

// Queue statuses, fixed by the table CHECK constraint.
const (
	QueuePending   = "pending"
	QueueExtracted = "extracted"
	QueueFailed    = "failed"
)

const extractQueueSchema = `
CREATE TABLE IF NOT EXISTS zmf_gene_extract_queue (
  image_id TEXT PRIMARY KEY,
  seq INTEGER NOT NULL,
  status TEXT NOT NULL
    CHECK(status IN ('pending','extracted','failed')),
  gene_id TEXT,
  reason TEXT NOT NULL DEFAULT '',
  updated_at DATETIME NOT NULL
);
`

// LikedChecker is the read port over zmf_pool_cards. Only a liked image may be
// extracted; the gene package does not open the pool store itself.
type LikedChecker interface {
	IsLiked(imageID string) (bool, error)
}

// ExtractQueue owns zmf_gene_extract_queue. One process, one writer.
type ExtractQueue struct {
	Store     *Store
	Source    SpecSource
	Extractor *Extractor
	Liked     LikedChecker
	mu        sync.Mutex
}

// QueueItem is one queue row as returned by the status endpoint.
type QueueItem struct {
	ImageID string `json:"image_id"`
	Seq     int    `json:"seq"`
	Status  string `json:"status"`
	GeneID  string `json:"gene_id,omitempty"`
	Reason  string `json:"reason,omitempty"`
	Reused  bool   `json:"reused,omitempty"`
}

// QueueStats is the per-status row count.
type QueueStats struct {
	Pending   int `json:"pending"`
	Extracted int `json:"extracted"`
	Failed    int `json:"failed"`
	Total     int `json:"total"`
}

// BatchReport is one RunBatch result. Pending is the number of rows the run
// started with; Extracted + Reused + Failed equals Pending.
type BatchReport struct {
	Pending     int         `json:"pending"`
	Extracted   int         `json:"extracted"`
	Reused      int         `json:"reused"`
	Failed      int         `json:"failed"`
	MarkedStale int         `json:"marked_stale"`
	Items       []QueueItem `json:"items"`
}

// NewExtractQueue wires a queue and creates its table if missing.
func NewExtractQueue(store *Store, source SpecSource, liked LikedChecker) (*ExtractQueue, error) {
	if store == nil || store.sql == nil {
		return nil, fmt.Errorf("%w: 未提供基因库", ErrInvalidArgument)
	}
	if source == nil {
		return nil, fmt.Errorf("%w: 未提供出图单来源", ErrInvalidArgument)
	}
	if _, err := store.sql.Exec(extractQueueSchema); err != nil {
		return nil, fmt.Errorf("init extract queue schema: %w", err)
	}
	return &ExtractQueue{
		Store:     store,
		Source:    source,
		Extractor: NewExtractor(store, source),
		Liked:     liked,
	}, nil
}

// Enqueue adds a liked image to the queue. An unknown or unliked image is
// rejected with ErrExtractNotLiked (HTTP 422). Re-enqueueing an existing row is
// a no-op so a double click cannot create a second job.
func (q *ExtractQueue) Enqueue(imageID string) error {
	imageID = strings.TrimSpace(imageID)
	if imageID == "" {
		return fmt.Errorf("%w: imageID 为空", ErrInvalidArgument)
	}
	if q.Liked == nil {
		return fmt.Errorf("%w: 未注入喜欢校验", ErrInvalidArgument)
	}
	liked, err := q.Liked.IsLiked(imageID)
	if err != nil {
		return err
	}
	if !liked {
		return fmt.Errorf("%w: %s", ErrExtractNotLiked, imageID)
	}

	q.mu.Lock()
	defer q.mu.Unlock()
	_, err = q.Store.sql.Exec(
		`INSERT INTO zmf_gene_extract_queue (image_id, seq, status, gene_id, reason, updated_at)
		 SELECT ?, COALESCE(MAX(seq), 0) + 1, 'pending', '', '', ?
		   FROM zmf_gene_extract_queue
		  WHERE true
		 ON CONFLICT(image_id) DO NOTHING`,
		imageID, q.Store.stamp(),
	)
	if err != nil {
		return fmt.Errorf("enqueue extract job: %w", err)
	}
	return nil
}

// RunBatch extracts every pending row in enqueue order.
//
// Idempotent by construction: only pending rows are read, and a row is moved to
// a terminal status before the next one starts. A second run therefore finds
// nothing pending, writes no card and changes no count.
func (q *ExtractQueue) RunBatch() (BatchReport, error) {
	q.mu.Lock()
	defer q.mu.Unlock()

	report := BatchReport{Items: []QueueItem{}}
	stale, err := q.Store.MarkStaleVersions(ExtractorVersion)
	if err != nil {
		return report, err
	}
	report.MarkedStale = stale

	pending, err := q.pendingItems()
	if err != nil {
		return report, err
	}
	report.Pending = len(pending)
	for _, item := range pending {
		outcome, err := q.processOne(item.ImageID)
		if err != nil {
			return report, err
		}
		report.Items = append(report.Items, outcome)
		switch outcome.Status {
		case QueueExtracted:
			if outcome.Reused {
				report.Reused++
			} else {
				report.Extracted++
			}
		case QueueFailed:
			report.Failed++
		}
	}
	return report, nil
}

// processOne handles a single pending row. It never returns an error for a
// per-image failure: those become a failed row so the batch keeps going.
func (q *ExtractQueue) processOne(imageID string) (QueueItem, error) {
	fail := func(cause error) (QueueItem, error) {
		reason := truncateReason(cause.Error())
		if err := q.mark(imageID, QueueFailed, "", reason); err != nil {
			return QueueItem{}, err
		}
		return QueueItem{ImageID: imageID, Status: QueueFailed, Reason: reason}, nil
	}

	data, err := q.Source.LoadSpecSource(imageID)
	if err != nil {
		return fail(err)
	}
	if strings.TrimSpace(data.ImageID) == "" {
		data.ImageID = imageID
	}
	if err := data.check(); err != nil {
		return fail(err)
	}

	_, meta, err := q.Extractor.extractFromData(data)
	if err != nil {
		return fail(err)
	}
	reused := meta.GeneID != GeneIDForImage(data.ImageID)
	if err := q.mark(imageID, QueueExtracted, meta.GeneID, ""); err != nil {
		return QueueItem{}, err
	}
	return QueueItem{
		ImageID: imageID,
		Status:  QueueExtracted,
		GeneID:  meta.GeneID,
		Reused:  reused,
	}, nil
}

// pendingItems returns the pending rows in enqueue order.
func (q *ExtractQueue) pendingItems() ([]QueueItem, error) {
	rows, err := q.Store.sql.Query(
		`SELECT image_id, seq FROM zmf_gene_extract_queue
		  WHERE status = 'pending'
		  ORDER BY seq ASC, image_id ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]QueueItem, 0, 8)
	for rows.Next() {
		var item QueueItem
		if err := rows.Scan(&item.ImageID, &item.Seq); err != nil {
			return nil, err
		}
		item.Status = QueuePending
		items = append(items, item)
	}
	return items, rows.Err()
}

func (q *ExtractQueue) mark(imageID, status, geneID, reason string) error {
	_, err := q.Store.sql.Exec(
		`UPDATE zmf_gene_extract_queue
		    SET status = ?, gene_id = ?, reason = ?, updated_at = ?
		  WHERE image_id = ?`,
		status, geneID, reason, q.Store.stamp(), imageID,
	)
	if err != nil {
		return fmt.Errorf("update extract job %s: %w", imageID, err)
	}
	return nil
}

// Stats returns the current per-status row count.
func (q *ExtractQueue) Stats() (QueueStats, error) {
	rows, err := q.Store.sql.Query(
		`SELECT status, COUNT(*) FROM zmf_gene_extract_queue GROUP BY status`,
	)
	if err != nil {
		return QueueStats{}, err
	}
	defer rows.Close()
	var stats QueueStats
	for rows.Next() {
		var (
			status string
			count  int
		)
		if err := rows.Scan(&status, &count); err != nil {
			return QueueStats{}, err
		}
		switch status {
		case QueuePending:
			stats.Pending = count
		case QueueExtracted:
			stats.Extracted = count
		case QueueFailed:
			stats.Failed = count
		}
		stats.Total += count
	}
	return stats, rows.Err()
}

// Snapshot returns every queue row in enqueue order.
func (q *ExtractQueue) Snapshot() ([]QueueItem, error) {
	rows, err := q.Store.sql.Query(
		`SELECT image_id, seq, status, COALESCE(gene_id, ''), reason
		   FROM zmf_gene_extract_queue
		  ORDER BY seq ASC, image_id ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]QueueItem, 0, 8)
	for rows.Next() {
		var item QueueItem
		if err := rows.Scan(&item.ImageID, &item.Seq, &item.Status, &item.GeneID, &item.Reason); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// truncateReason keeps a failure reason readable in one queue row.
func truncateReason(reason string) string {
	reason = strings.TrimSpace(reason)
	runes := []rune(reason)
	if len(runes) <= 300 {
		return reason
	}
	return string(runes[:300]) + "…"
}
