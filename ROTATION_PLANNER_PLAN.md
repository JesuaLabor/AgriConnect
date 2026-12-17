# Rotation planner: implementation plan (draft)

A farmer-only planning aid: pick up to three goals (save water, build soil, lower climate risk, earn more, save labor), get the best 12-month crop rotations, and send the chosen one to the Farm Calendar. No satellite data, no new personal data in version 1.

## Scope

**In (v1):** a fourth tab on `/finances` ("Rotation Planner", `#rotation`), a stateless suggest endpoint, an "Add to my calendar" action, a sourced reference dataset, tests.
**Out (later or never):** satellite or field-level data, saved plans, SMS, sensors, absolute water/nitrogen/methane figures, the municipal harvest outlook (a separate, small follow-up built from calendar counts).

## Honest-claims rules (this is a planning aid, not an advisory)
- Every figure in the dataset carries a source and year (DA, PSA, BSWM, IRRI/PhilRice) or is marked "estimate". Nothing unsourced is shown as fact.
- Water, soil, risk and labor are shown as relative levels (low / medium / high), never invented absolute numbers. Income is a range with its source and year.
- The screen says: "A planning aid based on typical values, not an official advisory. Ask your agricultural technician before changing what you plant."
- The dataset gets reviewed by an agronomist (the municipal agriculture office) before the tab ships to a pilot.

## Data

`backend/internal/rotation/data/crops.json` (embedded with `go:embed`, like `starter_guides.json`): about 24 crops, each with
`key`, `name`, `localNames`, `family` (for the family rule), `kind` (cereal, legume, vegetable, root, other), `cycleDays`, `plantingMonths` (windows per season), `water` / `labor` / `climateRisk` (1 to 3), `nitrogen` (-1 fixes, 0 neutral, +1 heavy feeder), `incomePerHa` {low, high, year, source}, `sources[]`.
Loading refuses any row with a field out of range, a duplicate key, a legume that does not fix nitrogen (or the reverse), or `basis: "sourced"` without named sources. Every shipped row is `basis: "estimate"` (the project's own relative judgement, not a quote from a survey) and the file carries `reviewed: false` until an agronomist signs it off; a test fails if it is marked reviewed by mistake, and the API (step 2) must pass `reviewed` and the note on to the screen. Income is a relative 1 to 3 level in v1, not a peso range (no figure is shown that nobody has sourced). The catalog has only 12 seeded crops and the Platform Admin edits it, so a key-must-exist-in-catalog test was dropped; matching prices by name is a later, optional step.

## Backend (Go, layering: router -> handler -> service -> models)

- `internal/rotation/` pure package (no DB): `Rules` (no same family twice in a row; a cycle must fit its planting window; a legume right after a heavy feeder earns a soil bonus; total fits in 12 months, fallow allowed), `Generate(start month, current crop)` builds every valid 2 to 4 step sequence, `Score(goals)` ranks with weights (goal 1 = 3, goal 2 = 2, goal 3 = 1).
- `models/rotation.go`: `RotationRequest{ Goals []Goal (1 to 3, enum), StartMonth, CurrentCrop? }`, `RotationOption{ Steps[] {crop, plantDate, harvestDate}, Levels{water, soil, risk, labor}, Income{low, high, source}, Why[] }`.
- `service/rotation_service.go`: `Suggest(ctx, farmerID, req)` validates (`ActivityInvalid`-style 400 with reason), returns the top 5. `Apply(ctx, farmerID, req)` creates the planting and harvest activities through the existing `FarmCalendarService.Create` (so its date limits, the 1,000-activity cap and ownership checks apply), max 8 per call.
- `handler/rotation_handler.go` and routes in `router.go`:
  `POST /api/rotation-planner/suggest`, `POST /api/rotation-planner/apply` (farmer role only, like finances and the calendar; `decodeBody`, so unknown fields are logged).
- Rate limit both (`RateLimit`), regenerate `router/testdata/routes.golden`, add rows to `AUTHZ_MATRIX.md`.
- Nothing stored, so `DATA_INVENTORY.md`, `my_export.go` and the anonymizer need no change. (Saving plans later adds all three, in the same commit.)

## Web

- `components/rotation/RotationTab.tsx` plus small pieces (`GoalPicker` as pressed-state chips, `OptionCard`, `LevelPill`, a 12-month strip), styled in `rotation.css` beside the other `fin-*` tabs; `api/rotation.ts`.
- Add `'rotation'` to `Tab` in `pages/FarmFinancialTrackerPage.tsx` (hash `#rotation`, title and subtitle, tab button). Use `const { success, error } = useToast()`.
- Rules from CLAUDE.md: shared `Icon` names (no emoji), `Modal` for the confirm step, every control labelled, levels shown in words not colour alone, tap targets 44 px, works at 360 px, a page title.
- Phone PWA: not in v1.

## Tests
- Go unit tests for `rotation` (each rule has a failing-case test and a mutation check; ranking changes with goals; deterministic output).
- Service tests (`Suggest` validation; `Apply` creates the right activities, refuses past the cap, never touches another farmer's calendar).
- Handler/route test for the golden file and a non-farmer 403.
- Dataset test (sources, ranges, catalog keys).
- e2e `58-rotation-planner`: farmer picks goals, sees ranked options, adds one to the calendar and finds the activities there; a buyer cannot call the endpoints. Add the tab to the accessibility scan in `25-accessibility.spec.ts`.
- Unit tests for any pure web helper (`cd web && npm run test:unit`).

## Status
Steps 1 to 4 are done on branch `feat/rotation-planner`. Step 1: `backend/internal/rotation` (dataset, rules, ranking) with tests and mutation checks. Suggest takes about 3.5 ms. Step 2: `service/rotation_service.go`, `handler/rotation_handler.go`, `models/rotation.go`, routes `GET /api/rotation-planner/crops`, `POST .../suggest` (30 a minute), `POST .../apply` (10 a minute), all farmer-only. `apply` takes the crop keys in order and the server works out and validates the dates (`rotation.Resolve`), skips activities already on the calendar (so a second press adds nothing) and adds the whole plan or nothing (`FarmCalendarService.CreateMany`). Routes golden file and AUTHZ_MATRIX updated. Step 3: the "Rotation Planner" tab on `/finances#rotation` (`components/rotation/*`, `api/rotation.ts`, shared types in `packages/shared`), goal chips with rank, start month, last crop, option cards (year strip, dated steps, level words, reasons), a confirm dialog before "Add to my calendar"; the plan sent is always the one the answer was made for. Suggestions now list distinct sets of crops (a reordering of the same crops is one idea). The four finance tabs are a 2x2 grid on a phone. Checked with axe (light and dark, desktop and 360 px) and no sideways scroll; Step 4: e2e `58-rotation-planner` (8 tests: role refusals, API refusals with the reason only, five distinct ranked ideas, apply dates/idempotence/privacy, on-screen goals/notice/confirm, the plan kept is the one shown, a server refusal in words, 360 px layout) and the page in `25-accessibility`; each guard has a mutation check (6 mutants, all caught); `CLAUDE.md` has the Rotation planner bullet. Step 5 (an agronomist reviews the dataset before any pilot) is a human task: `reviewed` stays false until then.

## Steps
1. Dataset and the `rotation` package with tests (the core; reviewable on its own).
2. Service, handler, routes, golden file, AUTHZ rows, Go and route tests.
3. Web tab, API client, styles, accessibility pass.
4. e2e spec, accessibility scan entry, `CLAUDE.md` bullet.
5. Agronomist review of the dataset and wording before any pilot sees it.

## Effort and risks
About 3 to 5 days of work, plus the dataset research, which is the real long pole.
- Wrong or stale numbers: mitigate with sources, ranges, the disclaimer and the agronomist review.
- Looks more certain than it is: relative levels only, "typical values" wording.
- Scope creep into satellite or field data: stays out of v1.

## Verification
`cd backend && go build ./... && go vet ./... && go test ./...` (with `TEST_MONGO_URI`, no SKIP lines); `cd web && npm run lint && npm run build && npm run test:unit`; `cd e2e && npm test -- 58-rotation-planner 25-accessibility`; check the golden file diff by hand; open the tab at desktop and 360 px.
