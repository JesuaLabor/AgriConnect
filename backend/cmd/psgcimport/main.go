// Command psgcimport builds the embedded PSGC dataset (internal/psgc/data/psgc.json.gz) from a flat masterlist.
//
//	go run ./cmd/psgcimport -in barangay_flat.json -version 2026-10 -source "..." [-out path] [-check]
//
// The input is a JSON array of {name, type, psgc_id, parent_psgc_id} (the format of the PSGC masterlist packages).
// It prints counts and, when a dataset already exists, a diff against it (added, removed, renamed, moved places), and
// refuses to write a dataset with a duplicate code, a missing parent or an unknown type. With -check nothing is written.
package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"sort"

	"github.com/agriconnect/backend/internal/psgc"
)

type row struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Code   string `json:"psgc_id"`
	Parent string `json:"parent_psgc_id"`
}

func main() {
	in := flag.String("in", "", "flat masterlist JSON")
	out := flag.String("out", "internal/psgc/data/psgc.json.gz", "dataset to write")
	version := flag.String("version", "", "release of the masterlist, for example 2026-10")
	source := flag.String("source", "", "where the masterlist came from")
	check := flag.Bool("check", false, "validate and diff only; write nothing")
	flag.Parse()
	if *in == "" || *version == "" || *source == "" {
		flag.Usage()
		os.Exit(2)
	}
	raw, err := os.ReadFile(*in)
	fail(err)
	var rows []row
	fail(json.Unmarshal(raw, &rows))

	places := make([][]string, 0, len(rows))
	for _, r := range rows {
		places = append(places, []string{r.Code, r.Name, r.Type, r.Parent})
	}
	sort.Slice(places, func(i, j int) bool { return places[i][0] < places[j][0] })
	file := map[string]interface{}{
		"meta":   psgc.Meta{Version: *version, Source: *source},
		"places": places,
	}
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	fail(json.NewEncoder(zw).Encode(file))
	fail(zw.Close())

	next, err := psgc.Load(buf.Bytes()) // validates: duplicate codes, unknown types, missing parents
	fail(err)
	fmt.Printf("version %s: %v\n", next.Meta.Version, next.Counts())

	if prev, err := psgc.Default(); err == nil && prev != nil && prev.Meta.Version != "" {
		diff(prev, next)
	}
	if *check {
		return
	}
	fail(os.WriteFile(*out, buf.Bytes(), 0o600))
	fmt.Printf("wrote %s (%d bytes)\n", *out, buf.Len())
}

func diff(prev, next *psgc.Index) {
	added, removed, renamed, moved := 0, 0, 0, 0
	show := func(kind string, n *int, p *psgc.Place) {
		*n++
		if *n <= 10 {
			fmt.Printf("  %s: %s %s (%s)\n", kind, p.Code, p.Name, p.Level)
		}
	}
	for _, p := range next.Regions() {
		walk(next, p, func(n *psgc.Place) {
			o, ok := prev.Get(n.Code)
			switch {
			case !ok:
				show("added", &added, n)
			case o.Name != n.Name:
				show("renamed", &renamed, n)
			case o.Parent != n.Parent:
				show("moved", &moved, n)
			}
		})
	}
	for _, p := range prev.Regions() {
		walk(prev, p, func(o *psgc.Place) {
			if _, ok := next.Get(o.Code); !ok {
				show("removed", &removed, o)
			}
		})
	}
	fmt.Printf("against the embedded dataset %s: %d added, %d removed, %d renamed, %d moved\n", prev.Meta.Version, added, removed, renamed, moved)
}

func walk(ix *psgc.Index, p *psgc.Place, fn func(*psgc.Place)) {
	fn(p)
	for _, c := range ix.Children(p.Code) {
		walk(ix, c, fn)
	}
}

func fail(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
