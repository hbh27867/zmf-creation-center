package store

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
)

// (a) foreign_keys must hold on every pooled connection, not just the one that
// happened to run the schema PRAGMA.
func TestForeignKeysOnEveryPooledConnection(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "fk.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	const conns = 4
	held := make([]*sql.Conn, conns)
	for i := range held {
		conn, err := db.sql.Conn(context.Background())
		if err != nil {
			t.Fatalf("acquire conn %d: %v", i, err)
		}
		defer conn.Close()
		held[i] = conn
	}

	values := make([]int, conns)
	errs := make([]error, conns)
	var wg sync.WaitGroup
	for i, conn := range held {
		wg.Add(1)
		go func(i int, conn *sql.Conn) {
			defer wg.Done()
			var one int
			if err := conn.QueryRowContext(context.Background(), `SELECT 1`).Scan(&one); err != nil {
				errs[i] = err
				return
			}
			errs[i] = conn.QueryRowContext(context.Background(), `PRAGMA foreign_keys`).Scan(&values[i])
		}(i, conn)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("conn %d: %v", i, err)
		}
	}
	for i, value := range values {
		if value != 1 {
			t.Fatalf("conn %d PRAGMA foreign_keys=%d want 1", i, value)
		}
	}
}

// (b) deleting a run must cascade through zmf_spec into zmf_spec_catalog.
func TestForeignKeyCascadeRemovesSpecAndCatalog(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "cascade.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	for i := 0; i < 20; i++ {
		runID := fmt.Sprintf("run-%02d", i)
		taskID := fmt.Sprintf("task-%02d", i)
		if err := db.InsertRun(&Run{ID: runID, Mode: "zmf"}, nil); err != nil {
			t.Fatalf("iteration %d insert run: %v", i, err)
		}
		if err := db.PutZMFSpec(ZMFSpec{TaskID: taskID, RunID: runID, CatalogMode: "legacy_recipe"}); err != nil {
			t.Fatalf("iteration %d put spec: %v", i, err)
		}
		if _, err := db.sql.Exec(`DELETE FROM runs WHERE id=?`, runID); err != nil {
			t.Fatalf("iteration %d delete run: %v", i, err)
		}
		checks := []struct{ table, query, id string }{
			{"runs", `SELECT COUNT(*) FROM runs WHERE id=?`, runID},
			{"zmf_spec", `SELECT COUNT(*) FROM zmf_spec WHERE task_id=?`, taskID},
			{"zmf_spec_catalog", `SELECT COUNT(*) FROM zmf_spec_catalog WHERE task_id=?`, taskID},
		}
		for _, check := range checks {
			var count int
			if err := db.sql.QueryRow(check.query, check.id).Scan(&count); err != nil {
				t.Fatalf("iteration %d count %s: %v", i, check.table, err)
			}
			if count != 0 {
				t.Fatalf("iteration %d: %s still has %d rows after cascade delete", i, check.table, count)
			}
		}
	}
}
