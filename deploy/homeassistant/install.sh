#!/usr/bin/env bash
# Copies the pcn integration (custom_components/pcn) to Home Assistant through the "Terminal & SSH"
# add-on. Run it on your computer from the repository; run it again to update. The previous copy
# is kept under /config/.pcn-backup/<time>/ (the newest --keep copies stay).
#
#   install.sh --host HOST --user USER [--port N] [--identity FILE] [--keep N] [--dry-run]
#
# Options (defaults in brackets):
#   --host HOST         address of Home Assistant as reachable by ssh
#   --user USER         user of the SSH add-on
#   --port N            SSH port of the add-on [22]
#   --identity FILE     private key for ssh, if not the default one
#   --keep N            backups to keep [3]
#   --dry-run           only show what would happen
#
# The files travel as a tar archive over plain ssh, so the add-on needs neither rsync nor SFTP.
# Home Assistant loads the new code only after a restart.
set -euo pipefail

host=""
user=""
port=22
identity=""
keep=3
dry=false
while [[ $# -gt 0 ]]; do
	case "$1" in
		--host) host="${2:-}"; shift 2 ;;
		--user) user="${2:-}"; shift 2 ;;
		--port) port="${2:-}"; shift 2 ;;
		--identity) identity="${2:-}"; shift 2 ;;
		--keep) keep="${2:-}"; shift 2 ;;
		--dry-run) dry=true; shift ;;
		-h | --help) sed -n '2,17p' "$0"; exit 0 ;;
		*) echo "unknown option $1" >&2; exit 2 ;;
	esac
done
[[ -n "$host" ]] || { echo "--host is required" >&2; exit 2; }
[[ -n "$user" ]] || { echo "--user is required" >&2; exit 2; }
[[ "$port" =~ ^[0-9]+$ ]] || { echo "--port must be a number" >&2; exit 2; }
[[ "$keep" =~ ^[0-9]+$ && "$keep" -ge 1 ]] || { echo "--keep must be 1 or more" >&2; exit 2; }
[[ -z "$identity" || -r "$identity" ]] || { echo "cannot read $identity" >&2; exit 2; }

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
src="$(cd "$here/../.." && pwd)/custom_components/pcn"
for f in manifest.json __init__.py config_flow.py translations/en.json; do
	[[ -f "$src/$f" ]] || { echo "missing $src/$f; run from a complete checkout" >&2; exit 1; }
done
version="$(sed -n 's/.*"version": *"\([^"]*\)".*/\1/p' "$src/manifest.json")"
stamp="$(date +%Y%m%d-%H%M%S)"
target="$user@$host"
upload="/tmp/pcn-upload-$stamp.tgz"

if $dry; then
	echo "would copy $src (version $version)"
	echo "  to $target:/config/custom_components/pcn over ssh port $port"
	echo "  keeping the previous copy in /config/.pcn-backup/$stamp (newest $keep kept)"
	exit 0
fi

work="$(mktemp -d /tmp/pcn-ha.XXXXXX)"
ssh_opts=(-p "$port" -o ControlMaster=auto -o "ControlPath=$work/%C" -o ControlPersist=60)
[[ -n "$identity" ]] && ssh_opts+=(-i "$identity")
cleanup() {
	ssh "${ssh_opts[@]}" -O exit "$target" >/dev/null 2>&1 || true
	rm -rf "$work"
}
trap cleanup EXIT

# COPYFILE_DISABLE keeps macOS metadata files (._*) out of the archive.
COPYFILE_DISABLE=1 tar -czf "$work/pcn.tgz" \
	--exclude '__pycache__' --exclude '.DS_Store' --exclude '._*' \
	-C "$(dirname "$src")" pcn

echo "copying pcn $version to $target ..."
ssh "${ssh_opts[@]}" "$target" "umask 077; cat > $upload" <"$work/pcn.tgz"

ssh "${ssh_opts[@]}" "$target" sh -s -- "$stamp" "$keep" "$upload" <<'REMOTE'
set -eu
stamp="$1"
keep="$2"
upload="$3"
fail() {
	rm -f "$upload"
	echo "error: $*" >&2
	exit 1
}
# The add-on shows the Home Assistant configuration at /config; newer ones also at /homeassistant.
cfg=""
for d in /config /homeassistant; do
	if [ -f "$d/configuration.yaml" ] || [ -d "$d/.storage" ]; then
		cfg="$d"
		break
	fi
done
[ -n "$cfg" ] || fail "no Home Assistant configuration found; connect to the Terminal & SSH add-on"
base="$cfg/custom_components"
backups="$cfg/.pcn-backup"
mkdir -p "$base"
incoming="$cfg/.pcn-incoming.$$"
rm -rf "$incoming"
mkdir -p "$incoming"
tar -xzf "$upload" -C "$incoming" || { rm -rf "$incoming"; fail "cannot unpack the upload"; }
rm -f "$upload"
[ -f "$incoming/pcn/manifest.json" ] || { rm -rf "$incoming"; fail "upload has no manifest.json"; }
if [ -d "$base/pcn" ]; then
	mkdir -p "$backups/$stamp"
	mv "$base/pcn" "$backups/$stamp/pcn"
	echo "previous copy kept in $backups/$stamp/pcn"
fi
mv "$incoming/pcn" "$base/pcn"
rmdir "$incoming"
if [ -d "$backups" ]; then
	set -- $(ls -1 "$backups" | sort)
	while [ "$#" -gt "$keep" ]; do
		rm -rf "${backups:?}/$1"
		shift
	done
fi
echo "installed to $base/pcn"
REMOTE

cat <<EOF

Done. Restart Home Assistant to load the integration (Settings > System > Restart, or
"ha core restart" in the SSH add-on). On first install, add it under Settings > Devices &
services > Add integration > Private Compute Network.
EOF
