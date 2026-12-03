#!/usr/bin/env bash
# Builds WASync.app (universal: arm64 + x86_64) and WASync-<version>.dmg.
# Run on macOS after `make macos-arm64 macos-amd64`.
# Optional signing/notarization env: APPLE_SIGN_IDENTITY, APPLE_ID, APPLE_TEAM_ID, APPLE_APP_PASSWORD
set -euo pipefail
cd "$(dirname "$0")/../.."
VERSION="${VERSION:-0.1.0}"
OUT=dist/macos
APP="$OUT/WASync.app"
rm -rf "$APP" && mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"
lipo -create -output "$APP/Contents/MacOS/wasync" "$OUT/wasync-arm64" "$OUT/wasync-amd64"
sed "s/__VERSION__/$VERSION/g" installers/macos/Info.plist > "$APP/Contents/Info.plist"

# Icon: build an .icns from the PNG
ICONSET=$(mktemp -d)/WASync.iconset && mkdir -p "$ICONSET"
for s in 16 32 128 256 512; do sips -z $s $s apps/local-app/assets/icon.png --out "$ICONSET/icon_${s}x${s}.png" >/dev/null; done
iconutil -c icns "$ICONSET" -o "$APP/Contents/Resources/WASync.icns"

if [[ -n "${APPLE_SIGN_IDENTITY:-}" ]]; then
  codesign --force --options runtime --timestamp --sign "$APPLE_SIGN_IDENTITY" "$APP"
fi

DMG="$OUT/WASync-$VERSION.dmg"
STAGE=$(mktemp -d) && cp -R "$APP" "$STAGE/" && ln -s /Applications "$STAGE/Applications"
hdiutil create -volname WASync -srcfolder "$STAGE" -ov -format UDZO "$DMG"

if [[ -n "${APPLE_SIGN_IDENTITY:-}" && -n "${APPLE_ID:-}" ]]; then
  codesign --sign "$APPLE_SIGN_IDENTITY" --timestamp "$DMG"
  xcrun notarytool submit "$DMG" --apple-id "$APPLE_ID" --team-id "$APPLE_TEAM_ID" --password "$APPLE_APP_PASSWORD" --wait
  xcrun stapler staple "$DMG"
fi
echo "Built $DMG"
