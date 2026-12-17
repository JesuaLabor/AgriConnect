// Command boundaryimport builds the embedded municipal boundary file (internal/psgc/data/boundaries.json.gz) from a GeoJSON file of
// municipality and city boundaries.
//
//	go run ./cmd/boundaryimport -in boundaries.geojson -code-prop ADM3_PCODE -version 2023-11 -source "..." -license "..." [-simplify 25] [-out path] [-check]
//
// Each feature must be a Polygon or MultiPolygon with its PSGC municipality code in the property named by -code-prop (a 10-digit code, or
// one with a prefix such as "PH", or one that lost its leading zero). Boundaries whose code the embedded PSGC does not know are not stored.
// It prints what matched, what did not, and how much simplifying removed. With -check nothing is written.
//
// The farm geotag's boundary check only informs the municipality's team. Do not import a file whose licence you have not confirmed allows
// redistribution inside this application; -license is required so the answer is recorded in the file.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/agriconnect/backend/internal/psgc"
)

func main() {
	in := flag.String("in", "", "GeoJSON FeatureCollection of municipality and city boundaries")
	out := flag.String("out", "internal/psgc/data/boundaries.json.gz", "file to write")
	prop := flag.String("code-prop", "", "name of the feature property that holds the PSGC municipality code")
	version := flag.String("version", "", "release of the boundary dataset, for example 2023-11")
	source := flag.String("source", "", "where the dataset came from")
	license := flag.String("license", "", "the licence the dataset is used under (required)")
	simplify := flag.Float64("simplify", 25, "simplify each ring to within this many metres (keep it under the 50 m the check allows)")
	check := flag.Bool("check", false, "validate and report only; write nothing")
	flag.Parse()
	if *in == "" || *prop == "" || *version == "" || *source == "" || *license == "" {
		flag.Usage()
		os.Exit(2)
	}
	if *simplify < 0 || *simplify > 40 {
		fmt.Fprintln(os.Stderr, "-simplify must be between 0 and 40 metres")
		os.Exit(2)
	}
	raw, err := os.ReadFile(*in)
	fail(err)
	gz, rep, err := psgc.BuildBoundaries(raw, *prop, *simplify, psgc.MustDefault(), psgc.BoundaryMeta{Version: *version, Source: *source, License: *license})
	fail(err)
	fmt.Printf("boundaries stored: %d\ncodes not in the PSGC (skipped): %d %v\nPSGC municipalities and cities without a boundary: %d %v\ncorners: %d -> %d\nfile size: %d bytes\n",
		rep.Matched, len(rep.Unknown), first(rep.Unknown, 10), rep.MissingBoundary, rep.MissingExamples, rep.Vertices, rep.Simple, len(gz))
	if rep.Matched == 0 {
		fail(fmt.Errorf("no boundary matched a PSGC code: check -code-prop"))
	}
	if *check {
		return
	}
	fail(os.WriteFile(*out, gz, 0o644)) // #nosec G306 G703 -- an operator tool: the path is the one the operator typed, and the file is public map data embedded in the binary
	fmt.Println("written", *out)
}

func first(s []string, n int) []string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func fail(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "boundaryimport:", err)
		os.Exit(1)
	}
}
