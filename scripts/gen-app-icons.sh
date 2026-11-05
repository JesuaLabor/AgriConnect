#!/usr/bin/env bash
# Makes every phone-app icon and splash image from the web app's PWA icon (web/public/pwa-512x512.png and pwa-maskable-512x512.png), so the
# installed app, the home-screen icon and the splash all show the same logo as the web app. Needs ImageMagick (magick).
# Writes: the Capacitor Android project (mobile/android/.../res), the old phone PWA's icons (mobile/public) and the Expo app's assets (app/assets).
set -euo pipefail
cd "$(dirname "$0")/.."
LOGO=web/public/pwa-512x512.png
MASK=web/public/pwa-maskable-512x512.png
BG='#FAF8F5'   # the web manifest's background colour
R=mobile/android/app/src/main/res

# canvas SIZE LOGO_PERCENT OUT SHAPE(square|round|rounded|none)  - the logo centred on a coloured (or transparent) canvas
canvas() {
  local s=$1 pct=$2 out=$3 shape=$4 l=$(( $1 * $2 / 100 ))
  local fill=$BG; [ "$shape" = none ] && fill=none
  magick -size "${s}x${s}" "xc:$fill" \( "$LOGO" -resize "${l}x${l}" \) -gravity center -composite -alpha set "$out"
  case $shape in
    round)   magick "$out" \( -size "${s}x${s}" xc:none -fill white -draw "circle $((s/2)),$((s/2)) $((s/2)),0" \) -compose DstIn -composite "$out" ;;
    rounded) magick "$out" \( -size "${s}x${s}" xc:none -fill white -draw "roundrectangle 0,0 $((s-1)),$((s-1)) $((s*22/100)),$((s*22/100))" \) -compose DstIn -composite "$out" ;;
  esac
}

# --- Capacitor Android project: legacy launcher icons, adaptive icon layers, splash images
for d in mdpi:1 hdpi:15 xhdpi:2 xxhdpi:3 xxxhdpi:4; do
  name=${d%%:*}; f=${d##*:}                       # f is the density times 10 for hdpi (1.5)
  [ "$f" = 15 ] && px_legacy=72 && px_adaptive=162 || { px_legacy=$((48 * f)); px_adaptive=$((108 * f)); }
  mkdir -p "$R/mipmap-$name"
  canvas "$px_legacy"   78 "$R/mipmap-$name/ic_launcher.png"            rounded
  canvas "$px_legacy"   74 "$R/mipmap-$name/ic_launcher_round.png"      round
  canvas "$px_adaptive" 61 "$R/mipmap-$name/ic_launcher_foreground.png" none   # inside the 66 dp safe zone
done
sed -i "s|<color name=\"ic_launcher_background\">[^<]*</color>|<color name=\"ic_launcher_background\">$BG</color>|" "$R/values/ic_launcher_background.xml"
mkdir -p "$R/mipmap-anydpi-v26"
for n in ic_launcher ic_launcher_round; do
  cat > "$R/mipmap-anydpi-v26/$n.xml" <<'X'
<?xml version="1.0" encoding="utf-8"?>
<adaptive-icon xmlns:android="http://schemas.android.com/apk/res/android">
    <background android:drawable="@color/ic_launcher_background"/>
    <foreground android:drawable="@mipmap/ic_launcher_foreground"/>
</adaptive-icon>
X
done
for f in $(find "$R" -name splash.png); do        # same size as the existing image: the logo centred on the background colour
  read -r w h < <(magick identify -format '%w %h\n' "$f"); m=$(( (w < h ? w : h) * 28 / 100 ))
  magick -size "${w}x${h}" "xc:$BG" \( "$LOGO" -resize "${m}x${m}" \) -gravity center -composite "$f"
done

# --- the old phone PWA (mobile/public)
magick "$LOGO" -resize 192x192 mobile/public/icons/icon-192.png
cp "$LOGO" mobile/public/icons/icon-512.png
cp "$MASK" mobile/public/icons/icon-maskable-512.png
magick "$MASK" -resize 180x180 mobile/public/apple-touch-icon.png

# --- the Expo app (app/assets)
A=app/assets
canvas 1024 78 "$A/icon.png" square
canvas 1024 61 "$A/android-icon-foreground.png" none
magick -size 1024x1024 "xc:$BG" "$A/android-icon-background.png"
# the themed (monochrome) icon: the dark parts of the logo as a white shape on a transparent background
M=$(mktemp --suffix=.png)
magick "$LOGO" -background white -alpha remove -colorspace Gray -negate -threshold 28% -resize 624x624 -background black -gravity center -extent 1024x1024 "$M"
magick -size 1024x1024 xc:white "$M" -alpha off -compose CopyOpacity -composite "$A/android-icon-monochrome.png"
rm -f "$M"
magick "$LOGO" -resize 1024x1024 "$A/splash-icon.png"
echo "icons written"
