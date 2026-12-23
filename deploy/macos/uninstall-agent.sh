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

run launchctl bootout "gui/$(id -u)/pcn.agent" 2>/dev/null || true
run rm -f "$HOME/Library/LaunchAgents/pcn.agent.plist"
run sudo launchctl bootout system/pcn.isolation 2>/dev/null || true
run sudo rm -f /Library/LaunchDaemons/pcn.isolation.plist /usr/local/libexec/pcn-isolation /etc/pf.anchors/pcn /var/run/pcn-isolation.state
run sudo pfctl -a com.apple/pcn -F all 2>/dev/null || true
echo "The agent is stopped and does not start again. Its programs stay, and so do its settings and caches in"
echo "~/Library/Application Support/Private Compute Network. Take the Mac out of the network with: pcn remove NAME"
