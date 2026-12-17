// Command fieldvalidate scores the Field Report against fields whose crop a person has checked on the ground (Phase 6 of the plan).
//
//	go run ./cmd/fieldvalidate -fields validation-data/fields.csv [-asof 2026-12-14] [-cache validation-data/cache] [-refresh] [-out report.md]
//
// It reads the REAL public imagery (Element 84 Earth Search), so it needs the internet. The photo numbers of each field are cached (they hold
// no coordinate) so the rules can be re-run and tuned without fetching again. The fields file holds real farmers' field locations: keep it
// outside git (validation-data/ is ignored), share it with nobody, and delete it when the validation is done. Only field ids are printed.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/agriconnect/backend/internal/fieldreport"
	"github.com/agriconnect/backend/internal/fieldreport/validate"
	"github.com/agriconnect/backend/internal/netguard"
)

func main() {
	fieldsFile := flag.String("fields", "", "CSV of checked fields: id, ring, truth, harvest, notes, share (optional)")
	cacheDir := flag.String("cache", "validation-data/cache", "where each field's photo numbers are kept")
	asOfFlag := flag.String("asof", "", "read the fields as of this day, YYYY-MM-DD (default today): lets a past season be scored")
	refresh := flag.Bool("refresh", false, "fetch the photos again even if they are cached")
	out := flag.String("out", "", "write the report here (default: print it)")
	flag.Parse()
	if *fieldsFile == "" {
		log.Fatal("usage: fieldvalidate -fields <fields.csv> [-asof YYYY-MM-DD] [-cache dir] [-refresh] [-out report.md]")
	}
	asOf := time.Now().UTC().Truncate(24 * time.Hour)
	if *asOfFlag != "" {
		d, err := time.Parse("2006-01-02", *asOfFlag)
		if err != nil {
			log.Fatal("-asof must be YYYY-MM-DD")
		}
		asOf = d
	}

	f, err := os.Open(filepath.Clean(*fieldsFile))
	if err != nil {
		log.Fatalf("cannot open the fields file: %v", err)
	}
	fields, err := validate.ParseCSV(f)
	_ = f.Close()
	if err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(*cacheDir, 0o750); err != nil {
		log.Fatal(err)
	}

	src := fieldreport.NewSource(netguard.NewClient(false))
	src.Now = func() time.Time { return asOf }

	results := make([]validate.Result, 0, len(fields))
	for i, vf := range fields {
		fmt.Fprintf(os.Stderr, "[%d/%d] %s\n", i+1, len(fields), vf.ID)
		res := validate.Result{ID: vf.ID, Truth: vf.Truth, Harvest: vf.Harvest, Share: vf.Share}
		series, err := load(src, vf, *cacheDir, asOf, *refresh)
		if err != nil {
			res.Failed, res.FailureNote = true, err.Error()
			results = append(results, res)
			continue
		}
		a := fieldreport.DefaultRules.Analyze(series, asOf)
		res.Predicted, res.Confidence, res.ScenesUsed = string(a.Crop.Crop), a.Crop.Confidence, len(series.Observations)
		res.Pixels = a.Pixels
		if a.Harvest != nil {
			res.WindowFrom, res.WindowTo = a.Harvest.From, a.Harvest.To
		}
		results = append(results, res)
	}

	md := validate.Markdown(results, validate.ProposedCriteria, asOf.Format("2006-01-02"))
	if *out == "" {
		fmt.Print(md)
		return
	}
	if err := os.WriteFile(*out, []byte(md), 0o600); err != nil {
		log.Fatal(err)
	}
	fmt.Fprintf(os.Stderr, "report written to %s\n", *out)
}

// load returns a field's photo numbers from the cache, or reads them from the imagery host and caches them.
func load(src *fieldreport.Source, vf validate.Field, dir string, asOf time.Time, refresh bool) (*fieldreport.Series, error) {
	name := filepath.Join(dir, vf.ID+"."+asOf.Format("2006-01-02")+".json")
	if !refresh {
		if b, err := os.ReadFile(filepath.Clean(name)); err == nil {
			if s, err := validate.DecodeSeries(b); err == nil {
				return s, nil
			}
		}
	}
	field, err := fieldreport.NewField(vf.Ring)
	if err != nil {
		return nil, fmt.Errorf("outline refused")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s, err := src.Series(ctx, field)
	if err != nil {
		return nil, fmt.Errorf("photos not read: %w", err)
	}
	if b, err := validate.EncodeSeries(s); err == nil {
		_ = os.WriteFile(name, b, 0o600)
	}
	return s, nil
}
