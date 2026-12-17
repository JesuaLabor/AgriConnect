# Field Report: checking it against real fields (Phase 6)

Until this is done, every Field Report says it is a pilot estimate that has not been checked against real fields, and that wording stays. This file is how to earn the right to change it. The tool is `backend/cmd/fieldvalidate`; the scoring is `backend/internal/fieldreport/validate`.

## What is being checked

Only what a person can verify by looking at a field:

- the **crop** (rice, corn, sugarcane, or "other / mixed", for which the right answer is "unclear");
- optionally the **harvest day** (did the real harvest fall inside the window the report gave?).

Health, the 30-day watch and the rice stage have no checkable truth without a repeated visit program. Do not claim they were validated.

## Collecting the fields (the owner's job)

1. **Who:** the municipal agriculture office's technicians, or farmers who agree. Each field needs the person's consent to use its location for this check; tell them the file stays on one computer and is deleted afterwards.
2. **How many:** at least 60 fields, at least 15 each of rice, corn and sugarcane, from at least two municipalities, and include some fields that are NOT one of the three (banana, pineapple, coconut, pasture, vegetables, fallow) and some mixed ones. Those are the cases where a confident wrong answer is most likely.
3. **When:** the crop must be what grew during the year being read. Record it at a visit or from the technician's own records, not from memory of a different season. Prefer to visit twice in one season for a handful of fields.
4. **What to record per field:** an id (not the farmer's name), the outline (the corners, as `longitude latitude` pairs, drawn on the same map the farmers will use or read from a GPS walk of the boundary), the crop, optionally the harvest day, and a short note (variety, planting date).

Fields file (`validation-data/fields.csv`, **never committed**: the folder is ignored, and it holds real people's field locations):

```csv
id,ring,truth,harvest,notes,share
bk-001,"125.0800 7.9000;125.0809 7.9000;125.0809 7.9009;125.0800 7.9009",rice,2026-11-05,wet season,
bk-002,"...",other,,pineapple,
bk-003,"...",mixed,,rice and corn side by side,60
```

`truth` is one of `rice`, `corn`, `sugarcane`, `other`, `mixed`. `share` (optional, mostly for `mixed`) is the checked percent of the field under its main crop, 0 to 100. **For the pixel reading, include at least 10 mixed outlines** (two crops, or a crop beside bare ground, trees or a building) and some outlines drawn loosely over a boundary.

## Running it

```
cd backend
go run ./cmd/fieldvalidate -fields ../validation-data/fields.csv -out ../validation-data/report.md
```

It reads the real public imagery (about 15 s a field from a home connection), caches each field's photo numbers (no coordinates) so the rules can be re-run in seconds, and prints only field ids. Use `-asof YYYY-MM-DD` to score a season that has already ended, `-refresh` to fetch again.

## The bars (a PROPOSAL: the owner and an agronomist approve or change them BEFORE the first real run)

Written down first so they cannot drift to fit the results (`validate.ProposedCriteria`):

| Check | Bar |
|---|---|
| Fields scored | at least 60, and 15 of each crop |
| Wrong among confident (high or medium) readings | at most 5% |
| Right among readings that named a crop | at least 85% |
| Fields where a crop was named at all | at least 60% ("unclear" is allowed, but not as the usual answer) |
| Mixed outlines read pixel by pixel | at least 10 |
| Single-crop fields that read as a "field" of the right crop (pixel verdict) | at least 80% |
| Mixed outlines NOT read as a single-crop field | at least 80% |
| Average error of the main crop's share (fields with a checked `share`) | at most 15 points |

The wrong-when-confident number is the one that matters: a farmer acts on a confident answer.

## Tuning without fooling ourselves

The thresholds in `fieldreport.Rules` are first guesses. When the bars are missed, tune them, but:

1. Split the fields once, at random, into a **tuning half** and a **held-out half** before looking at any result. Tune only on the first half. Report the second half's numbers; those are the ones to quote.
2. Change one rule at a time, with a test that shows why (the synthetic-curve tests in `analysis_test.go` stay green).
3. Re-score with the cached numbers, not new fetches.
4. A different season or region needs its own check: a pass in Bukidnon's wet season is not a pass for Cagayan's dry season.

## If the bars are met

- The notice may say how many fields were checked and the result, in plain words, with the season and region ("checked on 64 fields in two Bukidnon municipalities, 2026 wet season"). It must still say it is an estimate and that the farmer should confirm before acting.
- Keep the confidence labels, the "unclear" answer and the harvest wording ("a typical range, not a promise").
- Set `reviewed` to true only through a real review by an agronomist, recorded in the plan.

## If they are not

Keep the pilot wording. Read the "Wrong readings" table: which truth was read as what, at which confidence. Likely fixes are to answer "unclear" more often (always safe) rather than to add rules.

## What the first real run already showed

A smoke test of the pipeline on a Bukidnon location (not a checked field) took 13 s from a home connection (86 photos found, 27 read, 18 clear enough) and read a field that was green all year as **sugarcane with high confidence**. Trees, pasture, banana and pineapple look the same, so sugarcane is now capped at medium confidence and its reasons say so. Expect the validation to find more cases like this, and to want "unclear" more often.

## Privacy of the validation itself

The fields file and any report that links ids to people are personal data about real farmers. Keep them on one machine, share nothing outside the people who collected them, do not paste them into a chat or an issue, and delete them (and the cache) when the check is finished. The report prints ids only.
