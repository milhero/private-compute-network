#!/bin/bash
# Builds the menu bar app in release mode, assembles a .app bundle and signs it
# ad hoc ("Sign to Run Locally"). No Apple developer account or notarisation needed.
#
#   ./build.sh                      builds "build/Private Compute Network.app"
#   BUNDLE_ID=com.example.pcn ./build.sh
#   ./build.sh --open               builds and launches the app
#   ./build.sh --open --mock        builds and launches it with simulated data
set -euo pipefail

# Everything below can be overridden from the environment.
APP_NAME="${APP_NAME:-Private Compute Network}"
BUNDLE_ID="${BUNDLE_ID:-local.pcn.menubar}"
VERSION="${VERSION:-0.1.0}"
MIN_MACOS="26.0"
EXECUTABLE="PCNMenuBar"

ROOT="$(cd "$(dirname "$0")" && pwd)"
OUT="${OUT:-$ROOT/build}"
APP="$OUT/$APP_NAME.app"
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

echo "==> Signing ad hoc"
codesign --force --sign - "$APP"
codesign --verify --strict "$APP"

echo "==> Done: $APP"

if [[ "${1:-}" == "--open" ]]; then
    shift
    # Quit a running copy first, so the fresh build is the one in the menu bar.
    pkill -x "$EXECUTABLE" 2>/dev/null || true
    open "$APP" --args "$@"
fi
