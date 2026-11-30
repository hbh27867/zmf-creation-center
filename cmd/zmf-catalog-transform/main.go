package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/hbh27867/zmf-creation-center/client/internal/appdir"
	"github.com/hbh27867/zmf-creation-center/client/internal/store"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/catalog"
)

func main() {
	source := flag.String("source", "", "path to legacy handraw-skill/gallery/zmf-data.js")
	dbPath := flag.String("db", appdir.DBPath(), "path to the local SQLite database")
	ledgers := flag.String("ledgers", "", "root directory of 2026-11-29 ledger.json files")
	transform := flag.String("transform", catalog.V3TransformVersion, "transform version")
	flag.Parse()
	if *source == "" {
		fmt.Fprintln(os.Stderr, "usage: zmf-catalog-transform -source <zmf-data.js> [-db <db.sqlite>] [-ledgers <night-run-root>] [-transform <version>]")
		os.Exit(2)
	}
	db, err := store.Open(*dbPath)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer db.Close()
	imported, err := catalog.ImportLegacyFile(db, *source)
	if err != nil {
		log.Fatalf("import legacy catalog: %v", err)
	}
	attr := catalog.Attribution{
		Styles:         map[string]catalog.AttributionStat{},
		Colors:         map[string]catalog.AttributionStat{},
		Layouts:        map[string]catalog.AttributionStat{},
		WorkflowHashes: map[string]map[string]int{},
	}
	if *ledgers != "" {
		attr, err = catalog.LoadLedgerAttribution(*ledgers)
		if err != nil {
			log.Fatalf("load ledger attribution: %v", err)
		}
		hashTotal, hashComputed, err := catalog.BackfillLedgerTemplateHashes(db, *ledgers)
		if err != nil {
			log.Fatalf("backfill ledger template hashes: %v", err)
		}
		fmt.Printf("ledger_template_hash records=%d computed=%d pre_template_hash=%d\n", hashTotal, hashComputed, hashTotal-hashComputed)
	}
	stats, err := catalog.TransformV3(db, *transform, attr)
	if err != nil {
		log.Fatalf("transform v3 catalog: %v", err)
	}
	stats.AttributionRecords = attr.Records
	stats.Unattributable = attr.Unattributable
	out, err := json.MarshalIndent(stats, "", "  ")
	if err != nil {
		log.Fatalf("encode transform stats: %v", err)
	}
	fmt.Printf("legacy imported=%d skipped=%d\n", imported.Imported, imported.Skipped)
	fmt.Println(string(out))
}
