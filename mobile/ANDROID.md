# AgriConnect Android APK

The APK is the mobile PWA (`dist/`) wrapped in a Capacitor WebView, so the UI/UX is the same as the PWA mobile view. Gradle project: `android/`.

## One-time setup
- JDK 17 (`/usr/lib/jvm/java-17-openjdk`; JDK 26 breaks this Gradle/AGP version).
- Android SDK: command-line tools, then
  `sdkmanager "platform-tools" "platforms;android-34" "build-tools;34.0.0"` and `sdkmanager --licenses`.
  `export ANDROID_HOME=$HOME/Android/Sdk`.

## Build
1. Set the backend the phone will call: `VITE_API_URL=https://your-api.example` in `.env.production` (a LAN `http://192.168.x.x:8080` works if the phone is on the same Wi-Fi; `localhost` will not).
2. `npm run android:apk` → `AgriConnect-debug.apk` (install with `adb install -r` or copy to the phone).
   Or by hand: `npm run android:sync && cd android && ./gradlew assembleDebug`.

## Backend CORS
The app's origin is `https://localhost`. Local/LAN dev backends allow it by default; for a deployed backend add `https://localhost` to `CORS_ORIGINS`.

## Notes
- Debug APK only. A Play Store release needs a signing keystore and `./gradlew bundleRelease`.
- After changing web code, rebuild (the script re-syncs `dist/` into `android/`).
- `android/` is committed so builds are reproducible; `android/local.properties` and build outputs are git-ignored.

## Release hardening
- A normal build (`https://` API address) has no plain-http traffic, no mixed content, no Capacitor log output and no WebView debugging. `build-apk.sh` turns those on (`CAP_DEV=1`) only when the API address is plain `http://` (a LAN test build); never ship such a build.
- Android backup and device-to-device transfer are off (`allowBackup`, `fullBackupContent`, `data_extraction_rules.xml`): the app's sign-in material and saved data never leave the phone that way.
- Built and checked on the development machine (debug APK; `usesCleartextTraffic` false, `allowBackup` false). A signed release build needs your keystore and has not been run. After changing these files, build one and check with `aapt dump xmltree app-debug.apk AndroidManifest.xml` that `usesCleartextTraffic` is `false` for a release build.
