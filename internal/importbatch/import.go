package importbatch

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/hbh27867/zmf-creation-center/client/internal/store"
)

const AcceptanceBatchID = "20261129"

// LoadAcceptance reads and strictly validates the public ledger, then resolves
// only existing local contact sheets as previews. It does not create files.
func LoadAcceptance(csvPath string) ([]AcceptanceSample, error) {
	samples, err := ReadCSV(csvPath)
	if err != nil {
		return nil, err
	}
	if err := ValidateAcceptance(samples); err != nil {
		return nil, err
	}
	base := filepath.Dir(csvPath)
	for i := range samples {
		name := samples[i].ContactSheet
		if name == "" || strings.Contains(name, "://") {
			continue
		}
		path := name
		if !filepath.IsAbs(path) {
			path = filepath.Join(base, filepath.FromSlash(name))
		}
		if absolute, err := filepath.Abs(path); err == nil {
			path = absolute
		}
		info, err := os.Stat(path)
		if err == nil && !info.IsDir() {
			samples[i].PreviewPath = path
			samples[i].PreviewExists = true
		}
	}
	return samples, nil
}

// ImportAcceptance opens a local DB and imports the ledger in one transaction.
// Callers own the database path; no network or remote operation is performed.
func ImportAcceptance(csvPath, dbPath string) (store.AcceptanceImportReport, error) {
	samples, err := LoadAcceptance(csvPath)
	if err != nil {
		return store.AcceptanceImportReport{}, err
	}
	db, err := store.Open(dbPath)
	if err != nil {
		return store.AcceptanceImportReport{}, err
	}
	defer db.Close()
	report, err := db.ImportAcceptanceBatch(AcceptanceBatchID, samples)
	if err != nil {
		return report, fmt.Errorf("import %s: %w", AcceptanceBatchID, err)
	}
	return report, nil
}
