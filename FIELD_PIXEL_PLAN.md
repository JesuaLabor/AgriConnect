# Field Report: classify pixel by pixel, then roll up to the field

Status: Phase 1 DONE (grid and per-cell frames; see `fieldreport/grid.go`, `grid_test.go`; the lattice assumption was checked on 86 real photos, all tile origins are whole multiples of 20 m). Phase 2 DONE (`fieldreport/pixels.go`: per-cell reading with the existing rules, 3x3 vote, shares and verdict; `Rules.ReadPixels`). Phase 3 DONE (`analyzePixels` in `pixels.go`; `Analyze` uses the pixel verdict when it is not `off`; `analysis.pixels` in the answer; tests in `analysis_pixels_test.go`, mutants killed). Phase 4 DONE in code, not committed (web types `analysis.pixels`, a "By pixel: Rice 70%, Corn-like 30%" line on the report, a CSV row, unit test; no pixel map yet, no e2e because the e2e fake imagery is 1 ha, under the pixel threshold). Phase 5 DONE in code, not committed (`fieldvalidate` reports the pixel verdict and shares against the checked field, the checked `share` column, and a coordinate-free cache that keeps the pixel grid; pixel bars proposed in `FIELD_VALIDATION.md` for the owner to approve BEFORE the first real run; NO real validation has been run). Pixel map DONE in code, not committed (`PixelSummary.Map`, `PixelMap.tsx`, e2e). Phase 6 not started.

Phase 2 measurements. Live, 4 ha squares at 4 Bukidnon spots (not checked fields, coverage only): 9 to 20 clear dates per cell, every cell readable, classifying a field takes about 1 ms, reading the photos 6 to 13 s. So the sparse-series risk is smaller than feared at this field size; a spot with only 12 usable photos in the year (9 to 12 per cell) sits close to the 8-photo minimum. Three of the four spots read mostly as sugarcane: expected, because trees, pasture, banana and pineapple look the same (see the cane cap); this is why the pixel verdict must go through validation before it is trusted. Stability with corners 8 m off: the verdict held in 30 of 30, but the rice share moved by up to 0.15 (one 20 m pixel column of a 200 m field is 11 points), so the test bar is 0.15, not the 0.05 the plan first hoped for. Branch `feat/field-report`, after commit `662ef16` (edge margin, outline spread flag, stability test).

## Why

Today each photo is reduced to ONE number for the whole outline (mean NDVI, % water, % bare), and the rules read one curve. Two things follow:

- An outline over two crops gives one muddy curve. We only *flag* it (median spread of the pixels, `Rules.outline`); we cannot say "60% of this outline is rice".
- A farmer's health, growth stage and harvest window are read from that muddy curve, so they are wrong whenever the outline holds more than one thing.

Tanaw (the earlier project) classifies every 20 m pixel on its own series, cleans the labels with a neighbour vote, then rolls the pixels up ("Rice field" at 60%+ rice pixels, "Partly rice" at 25-60%). That gives a shares answer, makes mixed outlines a normal result and lets the field-level readings use only the pixels of the main crop.

## What is different from Tanaw (do not copy blindly)

- We read about 28 photos a year, not every pass. A pixel's own series is therefore sparse and cloud holes are per pixel. This is the main risk (see Risks).
- Their rice rule is "share of the pixel's past plantings that began in standing water"; ours is the existing cycle rules (`Rules.cycles`, `readCrop`). We reuse ours and tune them in Phase 6; we do not import their numbers.
- They cross-check rice against official BSWM maps (90.4%) and slope (over 4 degrees downgrades rice). We have neither. Slope is a later phase; BSWM maps are a validation source if their licence allows it.
- Corn is "not flooded and not long-season" there and here. Label it that way.

## Design

### 1. A common grid (the prerequisite)
Today `observe` takes the cells of EACH scene's own 20 m mask grid, so photos from different orbits do not line up and a pixel has no history.

- Build ONE grid per field, once: cell centres at 20 m in the field's lon/lat (dLat = 20 / 110574, dLon = 20 / (111320 cos lat)), north-up, covering the outline's box. Keep only cells whose whole square is inside the outline (the edge margin already built; keep the same `minCore` fallback).
- For each scene, bring each cell to the scene's UTM zone (`Cell.In`: same zone is exact; another zone goes through `UTMInverse` then `UTM`) and sample SCL, red and NIR there (`window.at`). Scenes in another zone then work too (today they are dropped at the zone filter; keep that filter as is, it is about the SSRF/asset guard, not about this).
- Result per scene: arrays over the grid cells: NDVI, mask class (veg, bare, water, cloud/other). Nothing else leaves `observe`.
- Invariant, tested: the mean of the matrix over clear cells equals today's `Observation.NDVI` within rounding (so Phase 1 changes no answer).

### 2. Per-pixel classification
- Matrix P cells x D dates (D <= `MaxDates`). A cell's series is its clear dates only.
- A cell gets a call only if it has at least `PixelMinPhotos` clear dates (start 8, as the field rule `MinPhotos`) and no gap over `PixelMaxGapDays` (start 120). Otherwise it is `unknown` (not counted either way).
- Run the existing `Rules.cycles` + `readCrop` on the cell's series (smoothed with the existing light smoothing), giving rice / corn / sugarcane / unclear and a per-pixel confidence. No new crop rules in this phase: the per-pixel reading must agree with the field reading when all cells are alike (test).
- 3x3 neighbour vote on the label grid (majority of the cell and its 8 neighbours that have a label; ties keep the cell's own label) to remove single-pixel speckle. Cells outside the outline do not vote.

### 3. Roll-up (the field verdict)
First-guess numbers, all in `Rules`, all unvalidated:
- Let n = labelled cells (rice, corn, sugarcane, unclear), shares by class.
- A crop with share >= `FieldMajority` (0.60): field is that crop ("Rice field"); confidence = existing field confidence, lowered one level when the share is under 0.8.
- A crop with 0.25 <= share < 0.60 and no other crop at 0.60: "Partly rice" (or corn/sugarcane): crop is named with the share and confidence at most "medium".
- No crop at 0.25 or more: `unclear` ("not clear").
- Two crops each at 0.25 or more: status `mixed`, and the report lists both with their shares. This REPLACES the median-spread heuristic once it is validated (keep both, with the spread rule as a fallback only when the field has fewer than `PixelModeMinCells` cells).
- Fewer than `PixelModeMinCells` core cells (start 30, about 1.2 ha at 20 m): do not classify pixels at all; use today's field-level method and say the field is small. A pixel answer from 10 cells is noise.

### 4. Field-level readings use the main crop's pixels only
Health, rice growth stage, 30-day watch and harvest window are computed today from the one mean curve. Change their input to the MEDIAN curve over the cells of the winning class (median, not mean, so a few odd cells do not drag it). All the existing rules and tests stay; only the series fed to them changes. For `unclear` or `mixed` fields they keep returning "unknown", as now.

### 5. API and screen
- `Analysis.Outline` grows from a status into `Analysis.Pixels`: `{cells, labelled, shares: {rice, corn, sugarcane, unclear}, status}`. Keep `Outline.status` for the existing screen text.
- Report text: "About 70% of your field reads as rice, 25% as corn-like crops." Corn is worded "corn-like (any dry-land crop)" and carries no confidence badge; sugarcane says "long-season crop" and keeps its cap at medium.
- Optional, separate step: a small picture of the classified pixels over the outline. The answer must stay free of coordinates, so send a grid in the outline's own box (rows, cols, one letter per cell, row 0 = north) and let the browser place it on its own corners (it already holds them). Decide with the owner whether it is worth it.

### 6. Cost and limits
- Reads do not grow: we already read SCL, red and NIR over the same box per scene; only the sampling changes. Memory: at most 50 ha is about 1,250 cells x 28 dates.
- Compute: per-cell cycle detection x 1,250 cells; measure (target well under 200 ms).
- Raising `MaxDates` from 28 to about 40 would help per-pixel series (cloud holes) at a cost of roughly 40% more reading time (a year costs about 18 s today). Decide after the Phase 3 measurement, not before.

## Phases (each ends with tests including a mutation check per guard; commit only when asked)

1. **Common grid and the matrix.** `observe` returns per-cell values on the field's grid. Series keeps today's per-photo means computed FROM the matrix. Tests: invariant (mean equals the old number), a field read by scenes in two UTM zones lines up, the edge margin and `EdgeOnly` behave as before, a hostile or cloudy cell never panics. Nothing user-visible changes; the existing tests must pass unchanged.
2. **Classify and roll up.** Per-cell calls, neighbour vote, shares and verdict, in a new file (`pixels.go`) with `Rules` numbers. Tests with the `fakeScene.field` hook: pure rice, pure corn-like, half and half (expect "mixed" with about 50/50), 70/30 (expect "rice field" or "partly" by the thresholds), single-pixel speckle removed by the vote, a field under 30 cells uses the old method, a cell with too few photos stays `unknown`. Stability test extended: the SHARES stay within 5 points when corners move by 8 m.
3. **Wire into the readings.** Winner-class median curve feeds health, stage, watch, harvest; shares go into `Analysis`; the spread heuristic stays as the small-field fallback. Re-run the 30 synthetic-curve seeds ("never confidently wrong") through the pixel path.
4. **Screen and wording.** Shares line, corn-like and long-season labels, CSV row, unit tests; e2e `59` and the accessibility scan. Optional pixel map decided here.
5. **Validation tooling.** `fieldvalidate` reports pixel shares and scores the field verdict against the checked field's crop (a majority-class check) and, where a field is known to be mixed, the share. Extend `FIELD_VALIDATION.md`: add mixed and edge cases to the 60 fields (at least 10 mixed outlines), pass bars for the verdict agreed BEFORE running.
6. **Later, separate:** slope check from a free elevation layer on the same STAC host (rice on over 4 degrees is downgraded); BSWM map comparison if the licence allows it.

## Risks

- **Sparse per-pixel series.** 28 photos a year minus cloud may leave a pixel with 10-14 clear dates; cycle detection on that is coarse (a 100-day rice season gets 7-8 samples). Mitigation: `PixelMinPhotos`, the vote, the median roll-up, and the Phase 3 measurement of how many cells end `unknown` on real fields. If most do, raise the scene cap or fall back to the field method for that field.
- **Unvalidated thresholds** (0.60 / 0.25 / 8 photos / 120 days / 30 cells). They are first guesses like every other rule; Phase 6 of the original plan applies to them too. Say "pilot" everywhere.
- **Small fields.** Under about 1.2 ha the pixel mode is off; the report must say why, not silently differ.
- **Two systems for a while** (field spread flag and pixel verdict). Keep the older one only as the fallback and remove it once the pixel verdict is validated, so there is one rule, not two.
- **Behaviour change.** Fields that read "rice, high" today may read "partly rice" or "mixed" after Phase 3. That is the point, but the owner should expect the existing demo answers to move.

## Decisions for the owner

1. Raise the scene cap (28 to about 40) if the per-pixel series prove too sparse? Recommended: decide after Phase 3 numbers.
2. Include the classified-pixel map on the report? Recommended: yes, as a later small step; it is the clearest proof of "partly rice".
3. Accept that the answer moves for existing fields (Phase 3), and that the old spread flag is removed after validation? Recommended: yes.
4. Is there a BSWM or other official crop map we may use for validation?
