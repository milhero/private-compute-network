#!/usr/bin/env bash
# Takes back what install-agent.sh set up, except the programs and the settings. Run it as your own
# user; it asks for the admin password for the system parts.
#
#   uninstall-agent.sh [--dry-run]
set -euo pipefail

dry=false
[[ "${1:-}" == --dry-run ]] && dry=true
[[ "$(id -u)" != 0 ]] || { echo "run this as your own user, not with sudo" >&2; exit 1; }

run() {
	if $dry; then echo "would run: $*"; else "$@"; fi
}

agent="gui/$(id -u)/pcn.agent"
running() { launchctl print "$agent" >/dev/null 2>&1; }
if running; then
	run launchctl bootout "$agent" || true
	# It ends its jobs first.
	for _ in $(seq 60); do
		! $dry && running || break
		sleep 1
	done
	if ! $dry && running; then
		echo "The agent does not stop, so the firewall rules stay." >&2
		exit 1
	fi
fi
run rm -f "$HOME/Library/LaunchAgents/pcn.agent.plist"

# The firewall rules stay until nothing is left that they hold back.
if command -v container >/dev/null && container system status >/dev/null 2>&1; then
	names="$(container list --all | awk 'NR > 1 && $1 ~ /^pcn-/ { print $1 }')"
	for name in $names; do run container delete --force "$name"; done
fi
# The isolation service lists the networks of jobs here. It looks every second, and a network goes with
# its last container.
if ! $dry; then
	sleep 3
	if [[ -s /var/run/pcn-isolation.state ]]; then
		echo "Networks of jobs are still there, so the firewall rules stay: container list --all" >&2
		exit 1
	fi
fi

if sudo launchctl print system/pcn.isolation >/dev/null 2>&1; then
	run sudo launchctl bootout system/pcn.isolation
fi
run sudo rm -f /Library/LaunchDaemons/pcn.isolation.plist /usr/local/libexec/pcn-isolation /etc/pf.anchors/pcn /var/run/pcn-isolation.state
run sudo pfctl -a com.apple/pcn -F all
echo "The agent is stopped and does not start again. Its programs stay, and so do its settings and caches in"
echo "$HOME/Library/Application Support/Private Compute Network. Take the Mac out of the network with: pcn remove NAME"
