# PWA Programs and My Farms (farmers only)

Owner decision (2026-12-20): the phone PWA (`mobile/`) is the pilot phone client and carries Programs and My Farms for farmers. Staff work stays on the web. Existing APIs only; no backend or `app/` change.

Defaults accepted for the open questions: copy shared types/helpers into `mobile/` with parity tests (Q1); no "all municipalities" toggle (Q2); no reapply after "Not approved" (Q3); a withdrawn verification shows as "Sent back" with the reason (Q4); client filtering by municipality (Q6). Q5: verify the decision-notification link. Q7 (owner hand step): add the PWA's address to the Mapbox `pk.` token restriction and set `VITE_MAPBOX_TOKEN` for the `mobile/` build.

Do not copy from the web page: fake local applications in localStorage, made-up reference codes, prefilled farm size/crop, "deadline" text for a program with no deadline.

## Placement
Farmer-only Dashboard cards "Programs" and "My Farms" (badge: sent-back farm / changed application). Home stays the active tab. Routes `/programs`, `/programs/:id`, `/programs/:id/apply`, `/programs/applications`, `/farms`, `/farms/new`, `/farms/:id/edit`. Other roles see "This screen is for farmer accounts. Staff use the website." with no data call.

## Programs (PRG)
- PRG-1 Browse `GET /api/programs`: cards (title, agency, municipality, deadline line only if set, action: Apply / Applied: status / View list / Closed), own municipality or open-to-all, search + chips Open / Applied / Closing in 14 days, honest error with Try again vs empty "No programs are open in your town right now. Check again later.", `ErrMunicipalityInactive` text verbatim. No stock photos.
- PRG-2 Details from the list answer; unknown id "This program is not available."; `requireVerifiedFarm` note linking to `/farms`; already applied shows status and "See my application".
- PRG-3 Apply: RSBSA number (required, autoComplete off), size and crops only when no farm chosen (no defaults), RSBSA card photo required (`POST /api/files` kind `rsbsa_card`, one card, label "RSBSA Card / Stub Photo"), remarks max 980. "Apply with one of my farms" (`GET /api/farms`, submitted/verified; required and verified-only when `requireVerifiedFarm`; no verified farm = explanation + link, Submit disabled). Submit `POST /api/programs/{id}/applications {rsbsaNumber, farmSizeHectares, cropsGrown, submittedDocs, farmId?}`. Server refusals verbatim (429 with `withRetryHint`). Success shows the real application. Duplicate guard: before a retry re-read `GET /api/programs/applications/my`; keep an uploaded card address for the retry. Online only (never the offline queue). Leaving a half-filled form asks first (`ConfirmSheet`).
- PRG-4 My applications `GET /api/programs/applications/my`, newest first, `StatusPill` words (Sent / Being checked / Approved / Not approved) + icon; detail with remarks as "Note from your municipality", approved next steps, signed card link from the answer (never stored; expired = "The photo link expired. Reload.").
- PRG-5 Beneficiary list: "View list" only when allowed; fetch `GET /api/programs/{id}/list` on tap with the token into a Blob (5-minute timeout, loading text), Open / Download, release the Blob URL, never cached or prefetched; offline disabled with a reason. No Apply on these programs.
- PRG-6 Offline read via `loadCached` with `CacheNote`. Cache keys are not per user: every row is cleared at sign-out and when a different person signs in (`db/userData.ts`). Saved applications keep no signed card link and no RSBSA number.

## My Farms (FRM)
- FRM-1 List `GET /api/farms`: name, hectares, barangay, crops, status chip, file count. Draft: Send, Change, Delete. Sent for checking: no actions + note. Verified: Change + "Location checked by your municipality. Not proof of ownership." Sent back: reason shown, "Fix and send again", Send, Change, Delete. Failed load = error + Try again (never the empty state). 20-farm cap. Privacy line. Server checks never shown.
- FRM-2 Editor: name (80), crops (5 x 40, shared `parseCrops`/`textProblem`); map = Mapbox Satellite free tier like web `mapConfig` (512 px tiles, Philippines bounds, min zoom 8, 500-tile budget, no device location, OSM in dev without token, "map not available" in production without token, "Place names" toggle with `aria-pressed`); crosshair + "Add a corner here" (44 px), tap to add, drag corners, Undo, Clear (confirm), sticky button bar; live `role=status` "N corners, about X ha"; `checkOutline` on every change; Save draft `POST /api/farms` / `PUT /api/farms/{id}`; verified-farm outline warning; submitted farm not editable; optional place search (web `PlaceSearch` rules); unsaved-corner leave guard; online only.
- FRM-3 Send: consent sheet with unchecked box (whole row 44 px), `POST /api/farms/{id}/submit {acceptShare:true}` only after ticking; save then send as two steps, keep the saved id after a failed send, never a second farm; refusals verbatim; busy state blocks double taps.
- FRM-4 Evidence: up to 5 JPG/PNG/WebP/PDF via `POST /api/files` kind `farm_evidence`, saved as `evidence:[{url,name}]`, "Remove <name>", server reasons verbatim (422 infected, 503 scanner down), signed links opened on demand, never stored.
- FRM-5 Delete draft or sent-back farm with `ConfirmSheet` ("Keep it" / "Delete farm"); online only.
- FRM-6 Offline list via `loadCached`, slimmed (no `ring`, no evidence links); Change disabled offline.

## Cross-cutting (X)
- X-1 Privacy: the outline (ring, centroid, any corner) never in a URL, console/log, error text, toast, label, notification, storage (localStorage, sessionStorage, IndexedDB, cache) or service worker; React memory only; cleared at sign-out. Add `api.mapbox.com` to the report-only CSP in `mobile/public/_headers`.
- X-2 Layout and a11y at 360 px: no sideways scroll, 44 px targets, 12 px text, 16 px inputs; labelled fields; `PageTitle` per page; `role=status`/`alert`; `aria-label` contains visible text; words + icon for status; map container labelled, accessible path via buttons; axe clean like `m9`; plain wording ("your municipality", never "LGU"); strings in one module per screen (Bisaya later); no emoji (`Icon`, add glyphs to both maps).
- X-3 Writes online only, disabled buttons say why; a failure never looks like success.
- X-4 Notification links open the right screen; badges from already-loaded data.
- X-5 Tests: mobile e2e per PRG/FRM/X with mutation checks (consent gate, required-farm gate, duplicate guard, offline disabled, outline never stored); parity test over `backend/internal/fieldreport/testdata/polygons.json`; isolation (other town's program not available, other farmer's farm 404); privacy test (outline not in storage, console, URL or non-`/api/farms` requests); 360 px layout spec.

## Out of scope
Staff/admin work, any backend or `app/` change, translation, editing/withdrawing applications, reapply, a separate revoked state, showing automatic checks, boundary check, device location or coordinate entry, offline writes, caching the beneficiary PDF, the other phone review findings unless they touch these screens.
