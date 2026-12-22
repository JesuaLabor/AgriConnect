# Option A: the Android app shows the website, cost estimate

For the post-pilot "one phone client" decision (phase E of `PILOT_READINESS_PLAN.md`). Status: estimate only, nothing decided or built. Numbers are rough developer-days for this team's way of working (tests, reviews and a mutation check per guard included), not calendar time.

## What option A means
The Capacitor shell (`mobile/android`, `mobile/capacitor.config.ts`) loads the web build (`web/dist`) instead of the phone app's build. The phone app (`mobile/src`) is then deleted. Farmers, buyers, suppliers and staff all use the same screens on a phone and on a computer.

## What the web already has
- Every governance and marketplace screen, already checked at 360/390/768 px for the seller lists (`57-manage-lists`) and in the accessibility scan at phone width (`25-accessibility`).
- Its own service worker (`vite-plugin-pwa`), live events, session renewal with the "Reconnecting" rules (`utils/sessionRefresh.ts` is already identical in both apps), the farm editor with the walkthrough, farm assisted marking, finances with calendar and rotation planner, field report: several of these do not exist in the phone app at all.

## What would have to move from the phone app into the web

| # | Piece | Phone app today | Web today | Work | Days |
|---|---|---|---|---|---|
| 1 | **Native sign-in storage** | `X-Client-Type: native`, refresh token in Keystore-backed secure storage (`api/index.ts`) | cookie only | add the native branch to the web API client; `CORS_ORIGINS` already lists the app origin | 2 |
| 2 | **Phone navigation** | bottom tab bar by role (`utils/tabs.ts`, `BottomTabBar`, `MoreScreen`), unread badge on Orders | sidebar + header | a phone tab bar in the web layout under 600 px, same rules and unit test; hide the sidebar there | 4 |
| 3 | **Offline reading** | Dexie: saved feeds, listings, orders, conversations, farms (`db/apiCache.ts`, `loadCached`, `slimFarms`, `slimListing`), wiped at sign-out (`db/userData.ts`) | none (the service worker no longer caches `/api/` on purpose) | port the Dexie layer and `loadCached` to the web, with the same slimming and wipe rules, `CacheNote` on each screen; DATA_INVENTORY rows | 6 |
| 4 | **Offline farm drafts** | `farmDrafts`, Send now, newer-copy choice | none | port into the web farm editor | 2 |
| 5 | **Walk the edge (GPS)** | `WalkPanel`, `utils/walkPath.ts`, live track | none | port into the web farm editor (only offered when the device has GPS) | 3 |
| 6 | **Push notifications** | Web Push card (`PushCard`, `push-sw.js`) | none | move to the web; note the Android WebView has no push service in either option (needs a native push plugin later, both options) | 2 |
| 7 | **Phone-only screens** | AgriBot `/assistant`, guides, people search, my products, order detail with quote sheet, cart per crop | all exist on the web but laid out for desktop | phone layout pass on each: one primary action, 44 px targets, sticky actions, no sideways scroll, axe at 360 px | 8 |
| 8 | **Shared sheet pattern** | `Sheet`, `ConfirmSheet` (bottom sheets) | `Modal` (centred dialogs) | a bottom-sheet variant of `Modal` under 600 px so dialogs feel like a phone app | 2 |
| 9 | **Copies and their drift test** | `fieldGeometry`, `farmUtils`, `types/farm.ts` copies checked by `mobile/unit/copies.test.ts` | the sources | nothing to port; the copies and the drift test are deleted | 0 |
| 10 | **Tests** | 28 phone specs in `e2e/tests/mobile/` | ~60 web specs | rewrite the phone specs against the web at phone viewport (most flows already exist on the web, so this is mostly re-pointing and new selectors) | 8 |
| 11 | **Build, release and docs** | `build-apk.sh`, `android.yml` build `mobile/` | | point the shell and the release workflow at `web/dist`, CSP and `_headers`, ANDROID.md, CLAUDE.md, delete `mobile/` | 2 |
| 12 | **Device pass** | | | 3 low-end Androids, weak signal, TalkBack (as in C2), fix what it finds | 4 |
| | **Total** | | | | **about 43 days** (range 35 to 55) |

Plus one full review round (code, security, UX) and the full gate: already counted in each row.

## Risks
1. **Weight on cheap phones.** The web is several times the phone app's size (more screens, Leaflet, charts). The first load over mobile data is slower; route splitting exists already (`React.lazy`), but a phone-width performance check is needed before deciding. Budget 2 to 3 more days if it needs trimming.
2. **Staff screens on a phone.** Staff would get every governance page in the app. Most are built for a desk (tables, maps, exports). Either accept "works but cramped" or hide them in the app (`Capacitor.isNativePlatform()`) and keep the old "use the website" note. Hiding is cheaper.
3. **Offline is the largest single piece.** If the pilot shows farmers are rarely offline, rows 3 and 4 shrink a lot (about 8 days saved).
4. **One release train.** A web bug now also breaks the app until the next APK. The app can load the hosted site instead of a bundled copy to avoid shipping APKs for every fix, but then it needs a connection to open: decide with the offline answer.

## What would make option A clearly right (from the pilot)
- Farmers mostly have signal when they use the app (offline rows matter less).
- The web loads acceptably on the test phones over mobile data.
- New features are being built twice and slowing work down.

## If option A is not chosen
Keep the phone app and move shared logic into `packages/shared` as features are touched (option C in the earlier note); delete the parked Expo app (`app/`) either way so only two clients remain.
