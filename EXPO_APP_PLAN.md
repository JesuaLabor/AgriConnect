# Plan: the Android app in Expo (React Native), matching the web app's phone view

Decided with the owner. The old `mobile/` project (a Vite PWA wrapped by Capacitor) is retired when this app reaches parity.

## Decisions
- **Reference design:** `web/` at phone width. The app copies it: layout, spacing, colours, type, wording, states and behaviour, light and dark. The old `mobile/` screens are only a source of API and logic.
- **Scope:** the member roles (farmer, buyer, supplier): marketplace, cart and checkout, orders and delivery quotes, payments with proof, chat, community, programs, prices, finances, guides, profile and settings, AgriBot. Admin, audit, billing and platform pages stay web-only.
- **Platform:** Android only. **Build:** Expo `prebuild` then local Gradle (`./gradlew assembleRelease`), no EAS. `app/android` is generated (never edited by hand, not committed).
- **Shared code:** `packages/shared` (types, pure helpers, design tokens) is used by `web/` and `app/`. The web imports it as `@agri/shared` (a Vite alias and a tsconfig path); the app through Metro (`app/metro.config.js`). This replaces the earlier rule that web and mobile keep separate API code for types and pure logic. Token storage, caching and offline stay separate per platform.
- **Design tokens** are generated from the web CSS (`node scripts/gen-tokens.mjs`; CI runs it with `--check`), never copied by hand.
- **Push (Android):** the Expo push service (a Firebase credential still sits behind it); the privacy notice must name both processors. The web keeps its Web Push.
- **Tests:** Maestro flows for the app; a visual and text parity check against the web at 390 px (see below). The 18 phone Playwright specs retire with `mobile/`.
- **Dark mode:** yes, like the web.

## Parity method (how "no discrepancy" is checked)
1. Tokens come from one source (above).
2. Shell components are built one for one with the web's: header bar, bottom navigation with avatar, sidebar drawer, modal, close button, icons, skeletons, toasts.
3. Per screen: the same labels and text (compared from the web's accessibility tree and the app's), and screenshots of the web at 390 px (light and dark) beside Maestro screenshots of the APK on an emulator with the same demo data. Every difference is reviewed; layout, spacing, colour, type and wording must match.
4. Allowed differences are platform ones only (camera picker, Android back button, Expo push) and are listed in one file; anything else is a defect.
Pixel-identical output between a native app and a browser is not the goal; the same layout, colours, wording and behaviour is.

## Phases
0. **Gate:** build the existing Capacitor APK on a phone and use it (the toolchain works: a debug APK was built here).
1. **Foundation:** `app/` skeleton, shared package, generated tokens, Android toolchain (platform 37, build-tools 37, NDK 27.1, JDK 17), a first APK, icons from the web logo (`scripts/gen-app-icons.sh`).
2. **Shell:** header bar, bottom navigation, drawer, modal, fonts (Plus Jakarta Sans, Inter), icons, skeletons, toasts, auth and sessions (the server already gives native clients the refresh token in the body, kept in secure storage).
3. **Screens**, in the order of the web phone navigation, each ported with its rules unchanged.
4. **Offline and push:** SQLite saved copies and the queue (wiped at sign-out), Expo push with the same generic text.
5. **Parity checks and Maestro flows**, security re-check (no tokens in plain storage, release refuses http, no debug flags, bundle check), `SECURITY_STATUS.md` updated.
6. **Release:** signed AAB/APK by local Gradle, Play listing needs (privacy policy, data-safety form from `DATA_INVENTORY.md`), retire `mobile/` and `android.yml`.

## Android build facts (checked)
- Build: `cd app && npx expo prebuild --platform android --clean --no-install`, then `cd android && ./gradlew assembleDebug|assembleRelease`, JDK 17. A light run on a laptop: `nice -n 19 ionice -c3 ./gradlew assembleRelease --no-daemon --max-workers=2 -Dorg.gradle.parallel=false -PreactNativeArchitectures=arm64-v8a` (a debug build took 1 to 3 minutes, a release build 12; the default builds four architectures at once and drives the CPU to 100% and 90 degrees C). `app.json` lists both release architectures (arm64-v8a, armeabi-v7a).
- Release manifest, read with `aapt dump xmltree`: `allowBackup` false (`android.allowBackup` in app.json), `usesCleartextTraffic` false (`expo-build-properties`), not debuggable. The debug APK always allows cleartext (Expo's debug manifest); never distribute a debug APK.
- Not done: signing with your keystore (the release APK here is signed with Expo's debug key), code shrinking (`enableMinifyInReleaseBuilds`, wait for a test on a real phone), a run on a phone.

## Working rules
- The Expo SDK changes between releases and the model's memory of it is out of date: read the versioned docs (`https://docs.expo.dev/versions/v<major>.0.0/`, `https://docs.expo.dev/llms.txt`) before writing code that touches an Expo or React Native API. Use `npx expo install` for packages.
- Run `npx tsc --noEmit` and `npx expo lint` before declaring work done.
- Each phase is its own commit, verified.
