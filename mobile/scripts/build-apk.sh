#!/usr/bin/env bash
# Builds a debug APK of the PWA with Capacitor + Gradle.
# Needs: JDK 17, Android SDK (ANDROID_HOME) with platform 34 + build-tools, and VITE_API_URL
# pointing at a backend the phone can reach (set in mobile/.env.production or the environment).
set -euo pipefail
cd "$(dirname "$0")/.."

if [ -z "${JAVA_HOME:-}" ] && [ -d /usr/lib/jvm/java-17-openjdk ]; then
  export JAVA_HOME=/usr/lib/jvm/java-17-openjdk   # Capacitor 6 / AGP 8.2 do not support JDK 26
fi
: "${ANDROID_HOME:=${ANDROID_SDK_ROOT:-$HOME/Android/Sdk}}"
[ -d "$ANDROID_HOME" ] || { echo "Android SDK not found. Set ANDROID_HOME (see mobile/ANDROID.md)." >&2; exit 1; }
export ANDROID_HOME ANDROID_SDK_ROOT="$ANDROID_HOME"
echo "sdk.dir=$ANDROID_HOME" > android/local.properties

# plain http, mixed content and WebView debugging only when the API address is plain http (a LAN test build)
case "${VITE_API_URL:-}" in http://*) export CAP_DEV=1 ;; esac
if [ -z "${VITE_API_URL:-}" ] && grep -qs '^VITE_API_URL=http://' .env.production; then export CAP_DEV=1; fi

npm run build
npx cap sync android
(cd android && ./gradlew assembleDebug)

OUT=android/app/build/outputs/apk/debug/app-debug.apk
cp "$OUT" AgriConnect-debug.apk
echo "APK: $(pwd)/AgriConnect-debug.apk"
