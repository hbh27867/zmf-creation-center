package pool

// P2 recovery: rebuild the pool from sidecars. Only images whose image_id is
// missing from zmf_pool_cards are inserted, so a healthy database is never
// duplicated and the scan is idempotent.

import (
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ScanAndRecover walks dir, reads every "*.zmf.json" and re-inserts the cards
// whose image_id is not in zmf_pool_cards. liked_at comes from the sidecar.
func (p *Pool) ScanAndRecover(dir string) (int, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return 0, fmt.Errorf("%w: 扫描目录为空", ErrInvalidArgument)
	}
	info, err := os.Stat(dir)
	if err != nil {
		return 0, fmt.Errorf("扫描目录: %w", err)
	}
	if !info.IsDir() {
		return 0, fmt.Errorf("%w: %s 不是目录", ErrInvalidArgument, dir)
	}

	var files []string
	err = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		if strings.HasSuffix(strings.ToLower(entry.Name()), SidecarSuffix) {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("遍历 sidecar: %w", err)
	}
	// Deterministic order so a partial failure always reports the same file.
	sort.Strings(files)

	restored := 0
	for _, file := range files {
		card, err := ReadSidecar(file)
		if err != nil {
			return restored, fmt.Errorf("解析 %s: %w", file, err)
		}
		exists, err := p.imageInPool(card.ImageID)
		if err != nil {
			return restored, err
		}
		if exists {
			continue
		}
		inserted, err := p.restoreCard(card)
		if err != nil {
			return restored, fmt.Errorf("恢复 %s: %w", file, err)
		}
		if inserted {
			restored++
		}
	}
	return restored, nil
}

func (p *Pool) imageInPool(imageID string) (bool, error) {
	var one int
	err := p.sql.QueryRow(`SELECT 1 FROM zmf_pool_cards WHERE image_id = ?`, imageID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("查询卡: %w", err)
	}
	return true, nil
}

// restoreCard inserts one card from its sidecar plus a freshly derived weights
// row. The sidecar carries no weight factors, so they are re-derived from the
// card state (rating 3, liked 0, pinned 0) exactly like a brand-new card.
func (p *Pool) restoreCard(card PoolCard) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	tx, err := p.sql.Begin()
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	geneID, err := p.resolvableGeneID(tx, card.GeneID)
	if err != nil {
		return false, err
	}
	if card.DisplayName == "" {
		card.DisplayName = card.ImageID
	}
	if len(card.SpecJSON) == 0 {
		card.SpecJSON = []byte("{}")
	}
	now := p.stamp()

	result, err := tx.Exec(
		`INSERT INTO zmf_pool_cards (
			card_id, image_id, task_id, spec_json, prompt_compiled, negative_full,
			workflow_sha256, catalog_version, gene_id, display_name, status, pinned,
			liked_count, reuse_count, liked_at, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, 0, 0, ?, ?)
		ON CONFLICT(image_id) DO NOTHING`,
		card.CardID, card.ImageID, card.TaskID, string(card.SpecJSON), card.PromptCompiled,
		card.NegativeFull, card.WorkflowSHA256, card.CatalogVersion, geneID,
		card.DisplayName, StatusActive, card.LikedAt.UTC().Format(poolTimeLayout), now,
	)
	if err != nil {
		return false, fmt.Errorf("插入卡: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	if affected == 0 {
		// Raced with a concurrent insert: nothing to restore, nothing to break.
		return false, nil
	}
	if _, err := p.updateWeightTx(tx, card.CardID); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

// resolvableGeneID keeps the foreign key honest: a sidecar whose gene card no
// longer exists restores the image with gene_id NULL instead of failing the
// whole recovery. The dangling reference is never silently pointed at another
// gene.
func (p *Pool) resolvableGeneID(q queryExecer, geneID string) (any, error) {
	geneID = strings.TrimSpace(geneID)
	if geneID == "" {
		return nil, nil
	}
	var one int
	err := q.QueryRow(`SELECT 1 FROM zmf_gene_cards WHERE gene_id = ?`, geneID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("查询基因卡: %w", err)
	}
	return geneID, nil
}
