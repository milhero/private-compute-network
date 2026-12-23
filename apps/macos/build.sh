#!/bin/bash
# Builds the menu bar app in release mode, assembles a .app bundle and signs it
# ad hoc ("Sign to Run Locally"). That needs no Apple developer account.
#
#   ./build.sh                      builds "build.noindex/Private Compute Network.app"
#   ./build.sh --install            builds, replaces the copy in /Applications and starts it
#   BUNDLE_ID=com.example.pcn ./build.sh
#   ./build.sh --open               builds and launches the app from the build folder
#   ./build.sh --open --mock        builds and launches it with simulated data
#   ./build.sh --dmg                builds the app and a disk image of it; needs dmgbuild
#
# PROGRAMS names a folder with pcn, pcn-hub and pcn-agent, such as dist/darwin-arm64. They go into the app,
# which can set up a Mac with them. For other Macs, SIGN_IDENTITY names a "Developer ID Application"
# certificate; with NOTARY_KEY_FILE, NOTARY_KEY_ID and NOTARY_ISSUER_ID Apple's notary service gets the image.
#
# The build folder ends in .noindex, so Spotlight does not list the build next to the installed
# app, and the build is removed from Launch Services: searching for the app always finds the copy
# in /Applications.
set -euo pipefail

# Everything below can be overridden from the environment.
APP_NAME="${APP_NAME:-Private Compute Network}"
BUNDLE_ID="${BUNDLE_ID:-local.pcn.menubar}"
MIN_MACOS="26.0"
EXECUTABLE="PCNMenuBar"
PROGRAMS="${PROGRAMS:-}"
SIGN_IDENTITY="${SIGN_IDENTITY:--}"

ROOT="$(cd "$(dirname "$0")" && pwd)"
OUT="${OUT:-$ROOT/build.noindex}"
INSTALL_DIR="${INSTALL_DIR:-/Applications}"
LSREGISTER=/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister
APP="$OUT/$APP_NAME.app"
# The last version tag, such as v0.3.0, and the commits since. macOS wants the bare number.
FULL_VERSION="${VERSION:-$(git -C "$ROOT" describe --tags --match 'v[0-9]*' --dirty 2>/dev/null || echo 0.0.0)}"
FULL_VERSION="${FULL_VERSION#v}"
VERSION="${FULL_VERSION%%-*}"
BUILD_NUMBER="${BUILD_NUMBER:-$(git -C "$ROOT" rev-list --count HEAD 2>/dev/null || echo 1)}"

echo "==> Compiling (release)"
swift build -c release --package-path "$ROOT" --product "$EXECUTABLE"
BIN_DIR="$(swift build -c release --package-path "$ROOT" --show-bin-path)"

echo "==> Assembling $APP"
rm -rf "$APP"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"
cp "$BIN_DIR/$EXECUTABLE" "$APP/Contents/MacOS/$EXECUTABLE"

# The app reads its words from the catalog itself, so the language chosen in its settings
# applies at once. The compiled .lproj folders tell macOS which languages the app has.
cp "$ROOT/Resources/Localizable.xcstrings" "$APP/Contents/Resources/Localizable.xcstrings"
xcrun xcstringstool compile "$ROOT/Resources/Localizable.xcstrings" --output-directory "$APP/Contents/Resources"

# Template images for the menu bar icon, one per state.
cp -R "$ROOT/Resources/MenuBar" "$APP/Contents/Resources/MenuBar"

ICON_KEY=""
if [[ -f "$ROOT/Resources/AppIcon.icns" ]]; then
    cp "$ROOT/Resources/AppIcon.icns" "$APP/Contents/Resources/AppIcon.icns"
    ICON_KEY="<key>CFBundleIconFile</key><string>AppIcon</string>"
fi

# LSUIElement starts the app without a Dock icon; it shows one when the user chose that in its settings.
# NSAllowsLocalNetworking lets it use plain HTTP to the agent on 127.0.0.1.
cat > "$APP/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>CFBundleDevelopmentRegion</key><string>en</string>
    <key>CFBundleLocalizations</key><array><string>en</string><string>de</string></array>
    <key>CFBundleExecutable</key><string>$EXECUTABLE</string>
    <key>CFBundleIdentifier</key><string>$BUNDLE_ID</string>
    <key>CFBundleInfoDictionaryVersion</key><string>6.0</string>
    <key>CFBundleName</key><string>PCN</string>
    <key>CFBundleDisplayName</key><string>$APP_NAME</string>
    <key>CFBundlePackageType</key><string>APPL</string>
    <key>CFBundleShortVersionString</key><string>$VERSION</string>
    <key>CFBundleVersion</key><string>$BUILD_NUMBER</string>
    <key>PCNVersion</key><string>$FULL_VERSION</string>
    $ICON_KEY
    <key>LSApplicationCategoryType</key><string>public.app-category.developer-tools</string>
    <key>LSMinimumSystemVersion</key><string>$MIN_MACOS</string>
    <key>LSUIElement</key><true/>
    <key>NSPrincipalClass</key><string>NSApplication</string>
    <key>NSAppTransportSecurity</key>
    <dict>
        <key>NSAllowsLocalNetworking</key><true/>
    </dict>
</dict>
</plist>
PLIST
plutil -lint -s "$APP/Contents/Info.plist"

if [[ -n "$PROGRAMS" ]]; then
    mkdir "$APP/Contents/Helpers"
    for p in pcn pcn-hub pcn-agent; do install -m 0755 "$PROGRAMS/$p" "$APP/Contents/Helpers/$p"; done
    cp "$ROOT/../../LICENSE" "$ROOT/../../NOTICE" "$PROGRAMS/THIRD_PARTY_LICENSES" "$APP/Contents/Resources/"
fi

sign() {
    if [[ "$SIGN_IDENTITY" == - ]]; then
        codesign --force --sign - "$1"
    else
        codesign --force --options runtime --timestamp --sign "$SIGN_IDENTITY" "$1"
    fi
}
echo "==> Signing ($([[ "$SIGN_IDENTITY" == - ]] && echo "ad hoc" || echo "$SIGN_IDENTITY"))"
if [[ -n "$PROGRAMS" ]]; then
    # What is inside has to be signed first.
    for p in pcn pcn-hub pcn-agent; do sign "$APP/Contents/Helpers/$p"; done
fi
sign "$APP"
codesign --verify --deep --strict "$APP"

# Only the installed copy is meant to be found and started by name.
"$LSREGISTER" -u "$APP" 2>/dev/null || true

echo "==> Done: $APP"

case "${1:-}" in
--dmg)
    DMG="$OUT/Private-Compute-Network.dmg"
    echo "==> Building $DMG"
    rm -f "$DMG"
    "${DMGBUILD:-dmgbuild}" -s "$ROOT/dmg/settings.py" -D app="$APP" -D folder="$ROOT/dmg" "$APP_NAME" "$DMG"
    if [[ "$SIGN_IDENTITY" != - ]]; then codesign --timestamp --sign "$SIGN_IDENTITY" "$DMG"; fi
    if [[ -n "${NOTARY_KEY_FILE:-}" ]]; then
        xcrun notarytool submit "$DMG" --key "$NOTARY_KEY_FILE" --key-id "$NOTARY_KEY_ID" --issuer "$NOTARY_ISSUER_ID" --wait
        xcrun stapler staple "$DMG"
    fi
    ;;
--open)
    shift
    # Quit a running copy first, so the fresh build is the one in the menu bar.
    pkill -x "$EXECUTABLE" 2>/dev/null || true
    open "$APP" --args "$@"
    ;;
--install)
    TARGET="$INSTALL_DIR/$APP_NAME.app"
    echo "==> Installing to $TARGET"
    pkill -x "$EXECUTABLE" 2>/dev/null || true
    rm -rf "$TARGET"
    ditto "$APP" "$TARGET"
    "$LSREGISTER" -f "$TARGET" 2>/dev/null || true
    open "$TARGET"
    ;;
esac
