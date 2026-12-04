package review

// Concrete adapters: the review package owns the ports, these two types connect
// them to the P2 pool and the P3.5 extraction queue. They live here instead of
// the server package so the review tests exercise the same code the server
// wires, instead of a copy of it.

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/gene"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/pool"
)

// PoolCards adapts zmf_pool_cards + zmf_gene_cards to the Cards port.
type PoolCards struct {
	Pool  *pool.Pool
	Genes *gene.Store
	// ImagePath resolves where the image file lives, so Remove can delete the
	// same-named sidecar. A nil resolver, or an empty answer, means the image
	// has no known path and therefore no sidecar to delete.
	ImagePath func(imageID string) (string, error)
}

// State reads one card plus whether a gene card already exists for the image.
func (c *PoolCards) State(imageID string) (CardState, error) {
	if c == nil || c.Pool == nil {
		return CardState{}, fmt.Errorf("%w: 未提供卡池", ErrInvalidArgument)
	}
	card, err := c.Pool.Get(pool.CardIDForImage(strings.TrimSpace(imageID)))
	if errors.Is(err, pool.ErrCardNotFound) {
		return CardState{}, nil
	}
	if err != nil {
		return CardState{}, err
	}
	state := CardState{
		Found:      true,
		CardID:     card.CardID,
		Status:     card.Status,
		ReuseCount: card.ReuseCount,
		HasGene:    strings.TrimSpace(card.GeneID) != "",
	}
	if !state.HasGene && c.Genes != nil {
		_, _, err := c.Genes.Get(gene.GeneIDForImage(card.ImageID))
		switch {
		case err == nil:
			state.HasGene = true
		case errors.Is(err, gene.ErrGeneCardNotFound):
		default:
			return CardState{}, err
		}
	}
	return state, nil
}

// ActiveCount is the number of active pool cards, the number the summary shows.
func (c *PoolCards) ActiveCount() (int, error) {
	if c == nil || c.Pool == nil {
		return 0, nil
	}
	cards, err := c.Pool.ListActive()
	if err != nil {
		return 0, err
	}
	return len(cards), nil
}

// Remove deletes a fresh card: its weights row, the card row and the sidecar
// next to the image. A missing card is not an error, so a retried undo stays
// idempotent.
func (c *PoolCards) Remove(imageID string) error {
	if c == nil || c.Pool == nil {
		return fmt.Errorf("%w: 未提供卡池", ErrInvalidArgument)
	}
	imageID = strings.TrimSpace(imageID)
	card, err := c.Pool.Get(pool.CardIDForImage(imageID))
	if errors.Is(err, pool.ErrCardNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := c.Pool.Remove(card.CardID); err != nil && !errors.Is(err, pool.ErrCardNotFound) {
		return err
	}
	path, err := c.imagePath(imageID)
	if err != nil {
		return err
	}
	if path == "" {
		return nil
	}
	if err := os.Remove(pool.SidecarPath(path)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("删除 sidecar: %w", err)
	}
	return nil
}

// Hide marks the card hidden. Nothing is deleted: a reused or extracted card
// must keep its row and its sidecar.
func (c *PoolCards) Hide(imageID string) error {
	if c == nil || c.Pool == nil {
		return fmt.Errorf("%w: 未提供卡池", ErrInvalidArgument)
	}
	card, err := c.Pool.Get(pool.CardIDForImage(strings.TrimSpace(imageID)))
	if errors.Is(err, pool.ErrCardNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return c.Pool.Hide(card.CardID)
}

func (c *PoolCards) imagePath(imageID string) (string, error) {
	if c.ImagePath == nil {
		return "", nil
	}
	path, err := c.ImagePath(imageID)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(path), nil
}

// GeneExtract adapts gene.ExtractQueue to the Extract port.
type GeneExtract struct {
	Queue *gene.ExtractQueue
}

// Enqueue adds one liked image to the P3.5 queue.
func (e *GeneExtract) Enqueue(imageID string) error {
	if e == nil || e.Queue == nil {
		return fmt.Errorf("%w: 未提供提取队列", ErrInvalidArgument)
	}
	return e.Queue.Enqueue(imageID)
}

// RunBatch runs the queue once and reduces the report to the four counts.
func (e *GeneExtract) RunBatch() (ExtractResult, error) {
	if e == nil || e.Queue == nil {
		return ExtractResult{}, fmt.Errorf("%w: 未提供提取队列", ErrInvalidArgument)
	}
	report, err := e.Queue.RunBatch()
	if err != nil {
		return ExtractResult{}, err
	}
	return ExtractResult{
		Pending:   report.Pending,
		Extracted: report.Extracted,
		Reused:    report.Reused,
		Failed:    report.Failed,
	}, nil
}
