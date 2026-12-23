#!/bin/sh
# Stops what runs from this package before its programs go. An update keeps everything.
set -e

case "$1" in
	remove | 0) ;;
	*) exit 0 ;;
esac

unit=/etc/systemd/system/pcn-agent.service
if [ -f "$unit" ] && grep -q '^ExecStart=/usr/bin/' "$unit"; then
	/usr/bin/pcn-agent service uninstall || true
fi
# The hub runs in a user's account, so its service belongs to that user.
if command -v loginctl >/dev/null; then
	loginctl list-users --no-legend 2>/dev/null | while read -r _ user _; do
		hub() { systemctl --user --machine="$user@.host" "$@" 2>/dev/null </dev/null; }
		case "$(hub show -p ExecStart pcn-hub.service)" in *"/usr/bin/pcn-hub "*) ;; *) continue ;; esac
		hub disable --now pcn-hub.service || true
		echo "The hub of $user no longer starts. Its data stays in the user's account." >&2
	done
fi
