# Philippine locations from the PSGC: implementation plan

Status: **phases 1 to 4 implemented (uncommitted)**; phases 5 and 6 are intentionally waiting for the production migration report. See section 11.

**Goal.** Replace the hand-written location list with the official Philippine Standard Geographic Code (PSGC) data, served by our own API, so that regions, provinces, cities, municipalities and barangays are complete, correct and updatable, and so that every place has a stable code.

## 1. What exists today (verified in the code)

| Area | Today |
|---|---|
| Data | One static file, `philippineLocations.ts` (about 129 KB), **copied identically** into `web/src/data/` and `mobile/src/data/`. |
| Coverage | 17 regions, 83 provinces, **451 municipalities and cities**, about **8,000 barangay names**. The real country has roughly 1,600 cities and municipalities and about 42,000 barangays (approximate figures from the PSA's publication; the exact numbers depend on the release), so the list covers only a fraction of the municipalities and barangays. A staff member of a missing municipality cannot even be placed. |
| Pickers | `web/src/components/LocationSelector.tsx` (used by register, profile, platform tenants, programs, approvals, LGU dashboard) and the mobile `RegisterScreen` and `ProfileScreen`; the region lists on the price pages and the new price alerts use `getRegions()`. |
| Stored values | **Names only**: `region`, `province`, `municipality`, `barangay` on users; the same on tenants (whose unique key is `region|province|municipality` in lower case), programs, price records (`region`), price alerts (`region`), audit entries (a snapshot). |
| Name comparisons | Case-insensitive **regular-expression matches on names**: price list and latest price (`region`), analytics, admin filters, program targeting by `municipality`, tenant lookup by place. The price outlier reference and the price alerts group by the region **string**. |
| Naming | Regions are labelled by us ("Region X - Northern Mindanao"); other sources write them differently, and municipality names have variants ("City of Manila", "Manila", accents, "(Capital)"). |

### Consequences

- Missing places and barangays; no way to add one without editing code and redeploying two apps.
- Every client downloads 129 KB of data, twice (web and mobile bundles).
- A spelling difference splits one place into two (for example in the price median or in a municipality's unique key).
- No code to join on, so you cannot reliably say "all prices in this province" or compare with PSA statistics.

## 2. The decision this plan is built on

Use the official **PSGC** (published by the Philippine Statistics Authority, updated about quarterly) as the single source of truth, but **serve it from our own API** instead of calling a community API from the apps.

Why not call a public community API at runtime: they are volunteer projects (for example psgc-api by [jeffreybernadas](https://github.com/jeffreybernadas/psgc-api) or [bkintanar](https://github.com/bkintanar/psgc-api)); free hosting can vanish, throttle or change its format; the mobile app must work offline; and I could not confirm their licenses or which PSGC release each one carries. Those projects remain useful as a cross-check when we import. The authoritative file is the PSA's own PSGC publication ([psa.gov.ph](https://psa.gov.ph)); **its reuse terms must be checked before we ship it** (D1).

## 3. The PSGC in one paragraph (so the design fits it)

Each place has a 10-digit **code** (region, province, municipality or city, barangay prefixes nested in it), a **name**, a **geographic level** (region, province, city, municipality, sub-municipality, barangay) and, for cities, a class. The hierarchy is not a clean four-level tree: Metro Manila (NCR) has districts instead of provinces; highly urbanized and independent cities sit directly under a region; BARMM has Special Geographic Areas; Manila has sub-municipalities. Codes and names change between releases (new barangays, renamed or reclassified places, newly created regions). The design must handle all of that without breaking old data.

## 4. Target design

### 4.1 Data and import

- A one-time and then quarterly **import tool** (`backend/cmd/psgcimport`) reads the PSA publication file (Excel or CSV) and writes one normalized, versioned dataset: `{ version, publishedAt, places: [{ code, name, level, parentCode, cityClass?, formerNames?, status }] }`.
- **Where it lives** (D2): recommended, the dataset is a JSON file committed to the repo (reviewed in a pull request like code, easy to diff between releases) and embedded in the backend binary with `go:embed`, then indexed in memory at start (about 42,000 barangays is a few MB; loading takes well under a second). No new infrastructure, no second source of truth. Alternative: a MongoDB collection filled by the import tool, so an update needs no redeploy; more moving parts and a production data task.
- The import prints a **diff report** against the previous release (added, renamed, removed, re-parented places) and **never deletes** a place that a record still uses: such a place is kept with `status: "retired"` and a pointer to its successor (`replacedBy`) when known.

### 4.2 API (public read, cacheable)

| Endpoint | Returns |
|---|---|
| `GET /api/locations/version` | `{ version, publishedAt, counts }` |
| `GET /api/locations?parent=<code>` | the children of a place; no `parent` returns the regions. Each item: `code`, `name`, `level`, `hasChildren`. Handles NCR districts, cities directly under a region, and BARMM areas by returning whatever the PSGC places under that parent, so the client never assumes "province". |
| `GET /api/locations/{code}` | the place with its **path** (region, province, city or municipality, barangay) for display and validation |
| `GET /api/locations/search?q=&level=&parent=` | name search (accent- and case-insensitive, "City of" and "(Capital)" ignored), capped at 25 results, for the pickers' search boxes |

`ETag` and `Cache-Control: max-age` keyed on the dataset version; rate limited like other public reads. A `?activeOnly` default hides retired places from pickers but not from lookups by code.

### 4.3 Data model: codes added next to names (additive)

Every place-bearing record gains **codes** beside its existing name fields, and keeps the names as a **display snapshot** (so old screens, exports and the audit trail read the same as before):

| Record | New fields |
|---|---|
| `users` | `region_code`, `province_code` (where one exists), `municipality_code`, `barangay_code` |
| `tenants` | the same; the unique key becomes the **municipality or city code** (the name key stays during the transition) |
| `programs`, `market_prices`, `price_watches` | `region_code` (and `municipality_code` where the record has a municipality) |
| `audit_logs` | unchanged (names are a historical snapshot) |

A place is stored as the **most specific code plus its path**, because the path is derived from the PSGC (a barangay code implies its municipality, province and region). This avoids the four fields disagreeing.

### 4.4 Validation and queries

- Registration, profile updates, tenant creation, program targeting and price recording **validate the code** against the dataset (it exists, is not retired, and its path matches the names sent). Unknown codes are refused with a clear message; a client that sends names only still works during the transition (the server resolves them to a code when exactly one place matches).
- Name regex queries are replaced by **code equality** (`region_code`, `municipality_code`), which is exact, indexable and spelling-proof. The price reference and the alerts group by `region_code`. List endpoints accept `regionCode` and keep the legacy `region` parameter until the last phase.
- Tenant uniqueness: one tenant per municipality or city **code**, fixing the "Valencia" versus "Valencia City" kind of split.

### 4.5 Clients (web and mobile)

- A new **`LocationPicker`** replaces `LocationSelector` in both apps. Same flow people know (region, province, city or municipality, barangay) but each step loads from the API, has a search box, and adapts to the PSGC shape (it shows "District" for NCR, goes straight to cities where there is no province). Keyboard accessible, with loading, error and "no results" states; the selected value is `{ code, name, path }`.
- **Caching:** responses are kept in memory and in the browser (IndexedDB for mobile, `localStorage` or the HTTP cache for web), keyed by the dataset version; a changed version clears them.
- **Offline (mobile PWA):** on sign-in the app prefetches the user's own region down to barangays, so the profile and registration still work offline for their own area. Other regions need a connection. The small top levels (about 100 regions and provinces) can also ship in the bundle as a fallback.
- `philippineLocations.ts` is **deleted from both apps** at the end (about 129 KB each, and the duplicate-maintenance problem with it).

## 5. Migration of existing data

An idempotent migration (runs at start like the tenant and crop migrations, and as a CLI with `--dry-run`) fills the codes for existing records:

1. **Regions**: a fixed table of our 17 labels to region codes (17 entries, hand-checked).
2. **Provinces, municipalities and cities, barangays**: match by **normalized name within the already matched parent** (lower case, accents and "ñ" folded, punctuation removed, "City of X" and "X City" and "(Capital)" variants, Roman numerals), never across parents. A match must be unique.
3. Anything that does not match uniquely is **left without a code** and reported (counts and the list), never guessed. Records without a code keep working by name exactly as today.
4. A Platform Admin screen **"Unmatched places"** (like the existing "Unmatched names" tab for crops) lists them and lets the admin pick the right place; users with an unmatched place are asked to confirm it at their next sign-in or profile edit.
5. Tenants are matched first (they are few and decide uniqueness); a tenant that matches two PSGC places stays by name until the admin resolves it.

The migration only **adds** fields. Rolling back is redeploying the previous version; the new fields are ignored.

## 6. Phases (each can ship and be reviewed on its own)

| Phase | Work | Check |
|---|---|---|
| 1 | Import tool, dataset file, in-memory index, the four read endpoints, tests with a small fixture and a test on the real file (counts, hierarchy integrity, no orphans) | `go build/vet/test` with Mongo, no SKIP; dataset diff report reviewed |
| 2 | `LocationPicker` on web (all current uses) reading the API, still storing names and **also** sending codes; server accepts both and fills the code from names when unique | `tsc`, lint, build, emoji guard, screenshots (light, dark, phone), e2e update |
| 3 | Add code fields to the models; write both name and code on create and update; validation; the migration with dry run and the "Unmatched places" screen | tests incl. idempotency and ambiguity; mutation checks on validation and matching |
| 4 | Mobile picker, offline prefetch of the user's area | mobile build, phone screenshots |
| 5 | Switch queries, price reference, alerts, tenant uniqueness and filters to codes; keep the legacy `region` parameter working | tests incl. cross-tenant isolation unchanged (existing and new e2e) |
| 6 | Remove `philippineLocations.ts` from both apps and the name-regex paths; docs; implementation notes | all checks green; bundle size drop recorded |

## 7. Tests

- **Dataset**: every place has a parent that exists (except regions), codes are unique, the path of each barangay is consistent, expected counts are within the release's published totals, retired places keep their `replacedBy`.
- **Endpoints**: children for each shape (region with provinces, NCR with districts, a city with no province, BARMM areas), search accent folding and caps, ETag and cache headers, rate limit.
- **Normalization and matching**: a table of tricky names ("City of Manila" and "Manila", "Sto. Tomas" and "Santo Tomas", "Dasmariñas", "Cotabato City", "Valencia" the city and the municipality of the same name in another province, roman numerals); ambiguity must stay unmatched.
- **Migration**: idempotent, dry run changes nothing, ambiguous and unknown places stay unmatched and are reported, existing records still readable.
- **Validation**: unknown, retired and inconsistent (code and names that disagree) places refused; names-only clients still accepted.
- **Tenant isolation**: unchanged behaviour with codes (the existing cross-tenant tests must pass untouched, plus new ones for the code-based key).
- **E2E (Playwright)**: pick a place at each level and by search, register with it, an unmatched legacy user is asked to confirm.
- Mutation checks on the validation rules, the matching rules (parent scoping, uniqueness), and the unique-tenant-by-code rule.

## 8. Risks and mitigations

| Risk | Mitigation |
|---|---|
| PSA terms for reuse are unclear | check and record them before shipping (D1); attribute the PSA; the import tool keeps the source file out of the repo if needed |
| Names do not match the PSGC, so old records stay unmatched | scoped normalized matching, dry run report, admin resolution screen, names keep working meanwhile |
| A release renames, merges or splits places | `retired` plus `replacedBy`, a diff report on each import, nothing used by data is ever deleted |
| Special structures (NCR districts, HUC cities, BARMM areas, sub-municipalities) break a four-step picker | the API returns whatever sits under a parent and the picker is built on "children of", not on fixed levels |
| Offline mobile cannot load other regions | prefetch the user's area at sign-in, bundle the top levels, clear message when a deeper level is not cached |
| Tenant uniqueness changes under live data | additive fields first, the code key added alongside the name key, switched only after the migration report is clean |
| Mistaken match moves a farmer to the wrong barangay | no guessing: unique matches only, ambiguous stay unmatched, user confirmation for unmatched |
| Large payloads | children only per request (a municipality has about 100 barangays at most), ETag and client cache, search capped |

## 9. Out of scope

- Maps, coordinates, geocoding, GPS "use my location", postal codes, population or boundary data.
- Municipality-level price comparison and alerts (the codes make them possible later; prices stay regional for now).
- Editing PSGC data inside the app (the dataset only changes through the import).
- Calling a third-party API at runtime.

## 10. Decisions needed from you

| # | Question | Recommendation |
|---|---|---|
| D1 | Source: the PSA's official PSGC publication (after checking its reuse terms), cross-checked against one open-source dataset? | Yes. I could not confirm licenses from search results alone, so please confirm the PSA terms (or I will read the page and report). |
| D2 | Where does the dataset live: committed file embedded in the backend, or a MongoDB collection loaded by the import tool? | Committed and embedded (no infrastructure, reviewable diffs). Move to MongoDB only if you want updates without a redeploy. |
| D3 | Add codes next to names and migrate gradually (additive), instead of replacing names at once? | Yes. |
| D4 | Unmatched legacy places: admin screen plus asking the user to confirm, never auto-guess? | Yes. |
| D5 | Mobile offline: prefetch the user's own region at sign-in and bundle regions and provinces? | Yes. |
| D6 | Tenant uniqueness by municipality or city code once the migration report is clean? | Yes. |
| D7 | Delete the static list from both apps at the end (phase 6)? | Yes, after phases 1 to 5 have been live for a release. |

## 11. Implementation notes

Built: phases 1 to 4. **Not built, on purpose:** phase 5 (switching name-based queries and the tenant key to codes) and phase 6 (deleting the static list), because both should wait until the migration has run on production data and its report is clean (D6, D7).

- **Source (D1).** The PSA website refuses automated downloads (HTTP 403), so the dataset was built from the October 2026 PSGC masterlist as packaged by the MIT-licensed `barangay` package (2026.10.12), which cites the PSA as its source: 18 regions (including the Negros Island Region), 82 provinces, 1,643 cities and municipalities, 14 sub-municipalities, 1 special geographic area and 42,010 barangays. `psgc.json.gz` carries its provenance (`version`, `source`). Please re-check the PSA's reuse terms and, when you can download the official file, rebuild with `psgcimport` (it prints what changed). The embedded file is 335 KB.
- **Dataset (D2).** Embedded in the binary and indexed in memory (no database collection).
- **Shapes.** The tree is generic ("children of"): provinces and highly urbanized or independent cities are listed under a region, Metro Manila's cities have no province, BARMM's special geographic area holds its municipalities, Manila's districts hold barangays. `Locate` turns any code into region, province, city or municipality and barangay.
- **Names.** Regions keep the labels the app always used (so every screen that splits at " - " still works); every other level uses the PSGC name ("City of Valencia"). Because the migration replaces matched names by the official ones, name-based filters stay consistent; old names are kept in `place_legacy`.
- **How well the old list matches.** Checked against the previous static list: 81 of 83 provinces (Metro Manila and North Cotabato need the aliases built in), about 94 percent of its 451 municipalities by name, and about 68 percent of its barangay names inside matched municipalities. Unmatched places are listed, never guessed.
- **Province "Negros Occidental" and others** now belong to the Negros Island Region in the PSGC, so their users move to that region (the migration reports this as a region change); cities that are not part of a province (Bacolod, Cebu City and the like) lose their province text.
- **Audit trail.** A tenant whose place was renamed keeps seeing its old audit entries (the legacy-scope match also uses `place_legacy`).
- **Pickers.** Web `LocationSelector` is now one API-driven drill-down used for register, profile and tenant creation; the region, province and municipality filters use `usePlaceLists`; the old native-select layout was removed. Mobile has a bottom-sheet picker and no longer bundles the static list. Registration requires a barangay, not a province.
- **Tests.** `psgc` package (integrity, shapes, locate, normalize, search, matching), handler (endpoints and ETag), service (tenant by code, register, profile, migration incl. idempotency, conflicts and the audit scope, unmatched and assign, region code on prices), router RBAC, Playwright `11-places`.

## 12. Phases 5 and 6 (done, before production)

There was no production data, so the deferral in section 11 no longer applied. Every comparison and filter of places now uses PSGC codes (tenant key, program list and eligibility, beneficiary-list access, price lists, price reference and alerts, dashboards, the Platform Admin's user list); `locationCode` is required on register and tenant creation and the only way to change a place. The static place list, `MigratePlaces`, `MigrateToTenants`, the "Unmatched places" page and endpoints, `place_legacy` and the tenant name key were deleted. See `CLAUDE.md` (Places). Found while doing it: invited staff and members did not carry their tenant's codes (fixed, tested), and the old region filter was an unanchored regex ("Region X" also matched "Region XI"; now exact by code).
