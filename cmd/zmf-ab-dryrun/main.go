package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/hbh27867/zmf-creation-center/client/internal/store"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/catalog"
)

// zmf-ab-dryrun exports the paired A/B control plan without submitting any
// generation task. It is a planning artifact only.
func main() {
	dbPath := flag.String("db", "", "SQLite database with legacy + v3 catalog")
	out := flag.String("out", "ZMF_AB_DRYRUN.json", "output JSON path")
	series := flag.String("series", "ST-SG-01", "series template id")
	reference := flag.String("reference", "", "reference image sha256 shared by both arms")
	recipes := flag.String("recipes", "", "comma-separated control_recipe_ids for the A arm")
	seedBase := flag.Int64("seed-base", 1000, "first seed")
	modelHash := flag.String("model-hash", "", "model_profile_hash")
	sourceHash := flag.String("source-hash", "", "source_data_hash")
	flag.Parse()
	if *dbPath == "" || *reference == "" || *recipes == "" {
		fmt.Fprintln(os.Stderr, "usage: zmf-ab-dryrun -db <db.sqlite> -reference <sha256> -recipes <id,id> [-out ZMF_AB_DRYRUN.json]")
		os.Exit(2)
	}
	db, err := store.Open(*dbPath)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer db.Close()
	plan, err := catalog.BuildControlPlan(db, catalog.ControlPlanInput{
		SeriesID: *series, ReferenceSHA: *reference, ControlRecipeIDs: splitCSV(*recipes),
		SeedBase: *seedBase, ModelProfileHash: *modelHash, SourceDataHash: *sourceHash,
	})
	if err != nil {
		log.Fatalf("build control plan: %v", err)
	}
	raw, err := json.MarshalIndent(plan, "", "  ")
	if err != nil {
		log.Fatalf("encode plan: %v", err)
	}
	if err := os.WriteFile(*out, raw, 0o644); err != nil {
		log.Fatalf("write %s: %v", *out, err)
	}
	fmt.Printf("dryrun written=%s drafts=%d arms=%v (no generation submitted)\n", *out, len(plan.Drafts), plan.Arms)
}

func splitCSV(value string) []string {
	var out []string
	start := 0
	for i := 0; i <= len(value); i++ {
		if i == len(value) || value[i] == ',' {
			if item := value[start:i]; item != "" {
				out = append(out, item)
			}
			start = i + 1
		}
	}
	return out
}
