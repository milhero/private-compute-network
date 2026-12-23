#!/usr/bin/env bash
# Builds the disk image with the Mac app on a runner of the CI and checks it:
#
#   mac-app.sh PROGRAMS    a folder with pcn, pcn-hub, pcn-agent and THIRD_PARTY_LICENSES
#
# With MACOS_SIGN_P12 and the other secrets of the release, it is signed and notarized for other Macs.
set -euo pipefail
# They stay in this shell; no program below finds them in its environment.
export -n MACOS_SIGN_P12 MACOS_SIGN_PASSWORD MACOS_NOTARY_KEY

root="$(cd "$(dirname "$0")/../.." && pwd)"
PROGRAMS="$(cd "$1" && pwd)"
export PROGRAMS
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

python3 -m venv "$work/python"
"$work/python/bin/pip" install -q --require-hashes --only-binary :all: -r "$root/deploy/release/dmgbuild.txt"
export DMGBUILD="$work/python/bin/dmgbuild"

if [[ -n "${MACOS_SIGN_P12:-}" ]]; then
	keychain="$work/sign.keychain-db" password="$(uuidgen)"
	security create-keychain -p "$password" "$keychain"
	security set-keychain-settings -lut 3600 "$keychain"
	security unlock-keychain -p "$password" "$keychain"
	base64 -d <<< "$MACOS_SIGN_P12" > "$work/sign.p12"
	security import "$work/sign.p12" -k "$keychain" -P "$MACOS_SIGN_PASSWORD" -T /usr/bin/codesign
	security set-key-partition-list -S apple-tool:,apple: -s -k "$password" "$keychain" > /dev/null
	security list-keychains -d user -s "$keychain" login.keychain-db
	base64 -d <<< "$MACOS_NOTARY_KEY" > "$work/notary.p8"
	SIGN_IDENTITY="$(security find-identity -v -p codesigning "$keychain" | awk 'NR == 1 { print $2 }')"
	NOTARY_KEY_FILE="$work/notary.p8" NOTARY_KEY_ID="$MACOS_NOTARY_KEY_ID" NOTARY_ISSUER_ID="$MACOS_NOTARY_ISSUER_ID"
	export SIGN_IDENTITY NOTARY_KEY_FILE NOTARY_KEY_ID NOTARY_ISSUER_ID
fi

# Not the one of an app somebody built for themselves, so both keep their own settings.
export BUNDLE_ID=de.milanronnenberg.pcn
"$root/apps/macos/build.sh" --dmg

echo "==> Checking the image"
hdiutil attach -nobrowse -readonly -mountpoint "$work/image" "$root/apps/macos/build.noindex/Private-Compute-Network.dmg" > /dev/null
app="$work/image/Private Compute Network.app"
ok=true
codesign --verify --deep --strict "$app" || ok=false
[[ "$(readlink "$work/image/Applications")" == /Applications ]] || ok=false
for p in pcn pcn-hub pcn-agent; do "$app/Contents/Helpers/$p" --version || ok=false; done
if [[ -n "${MACOS_SIGN_P12:-}" ]]; then spctl --assess --type execute "$app" || ok=false; fi
hdiutil detach "$work/image" > /dev/null
$ok || { echo "the image is not what it should be" >&2; exit 1; }
