#!/usr/bin/env bash
# Takes back what install-agent.sh set up, except the programs and the settings. Run as root.
#
#   uninstall-agent.sh [--dry-run]
set -euo pipefail

dry=false
[[ "${1:-}" == --dry-run ]] && dry=true
$dry || [[ $EUID -eq 0 ]] || { echo "run as root (or with --dry-run)" >&2; exit 1; }

run() {
	if $dry; then echo "would run: $*"; else "$@"; fi
}

for unit in pcn-agent.service pcn-isolation.service; do
	[[ -f "/etc/systemd/system/$unit" ]] || continue
	run systemctl disable --now "$unit"
	run rm "/etc/systemd/system/$unit"
done
run systemctl daemon-reload
run rm -f /etc/pcn-isolation.nft /etc/polkit-1/rules.d/50-pcn-awake.rules
echo "The agent is stopped and does not start again. Its programs stay, and so do /etc/pcn and"
echo "/var/lib/pcn with its settings and caches. Take the device out of the network with: pcn remove NAME"
