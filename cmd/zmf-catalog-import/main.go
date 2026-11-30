package main

import (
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
	flag.Parse()
	if *source == "" {
		fmt.Fprintln(os.Stderr, "usage: zmf-catalog-import -source <zmf-data.js> [-db <db.sqlite>]")
		os.Exit(2)
	}
	db, err := store.Open(*dbPath)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer db.Close()
	result, err := catalog.ImportLegacyFile(db, *source)
	if err != nil {
		log.Fatalf("import legacy catalog: %v", err)
	}
	fmt.Printf("source_sha256=%s source_version=%s imported=%d skipped=%d\n", result.SourceSHA256, result.SourceVersion, result.Imported, result.Skipped)
	fmt.Printf("counts style=%d color=%d layout=%d scene=%d recipe=%d lamp=%d compguide=%d\n",
		result.Counts[catalog.LegacyTrackStyle], result.Counts[catalog.LegacyTrackColor],
		result.Counts[catalog.LegacyTrackLayout], result.Counts[catalog.LegacyTrackScene],
		result.Counts[catalog.LegacyTrackRecipe], result.Counts[catalog.LegacyTrackLAMP],
		result.Counts[catalog.LegacyTrackCompGuide])
}
