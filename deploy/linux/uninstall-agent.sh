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
remove_unit() {
	[[ -f "/etc/systemd/system/$1" ]] || return 0
	run systemctl disable --now "$1"
	run rm "/etc/systemd/system/$1"
}

remove_unit pcn-agent.service

# The firewall rules stay until nothing is left that they hold back.
if command -v docker >/dev/null; then
	if ! ids="$(docker ps -aq --filter label=pcn.managed=true)"; then
		echo "Docker does not answer, so jobs may still run. The firewall rules stay; run this again once it does." >&2
		exit 1
	fi
	for id in $ids; do run docker rm --force "$id"; done
	for id in $(docker network ls -q --filter label=pcn.managed=true); do run docker network rm "$id"; done
	if ! left="$(docker ps -aq --filter label=pcn.managed=true)" || { ! $dry && [[ -n "$left" ]]; }; then
		echo "Containers of jobs are still there, so the firewall rules stay: docker ps --filter label=pcn.managed=true" >&2
		exit 1
	fi
fi

remove_unit pcn-isolation.service
run systemctl daemon-reload
run rm -f /etc/pcn-isolation.nft /etc/polkit-1/rules.d/50-pcn-awake.rules
echo "The agent is stopped and does not start again. Its programs stay, and so do /etc/pcn and"
echo "/var/lib/pcn with its settings and caches. Take the device out of the network with: pcn remove NAME"
