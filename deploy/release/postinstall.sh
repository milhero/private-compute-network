#!/bin/sh
# After an update the services that run take the new programs.
set -e

unit=/etc/systemd/system/pcn-agent.service
if [ -f "$unit" ] && grep -q '^ExecStart=/usr/bin/' "$unit"; then
	/usr/bin/pcn-agent service install || echo "The agent still runs the earlier version. Then: sudo pcn-agent service install" >&2
fi
# The hub runs in a user's account, so its service belongs to that user.
if command -v loginctl >/dev/null; then
	loginctl list-users --no-legend 2>/dev/null | while read -r _ user _; do
		hub() { systemctl --user --machine="$user@.host" "$@" 2>/dev/null </dev/null; }
		case "$(hub show -p ExecStart pcn-hub.service)" in *"/usr/bin/pcn-hub "*) ;; *) continue ;; esac
		hub is-active --quiet pcn-hub.service || continue
		hub restart pcn-hub.service || echo "The hub of $user still runs the earlier version. As $user: systemctl --user restart pcn-hub" >&2
	done
fi
for p in pcn pcn-agent pcn-hub; do
	[ ! -e "/usr/local/bin/$p" ] || echo "/usr/local/bin/$p is another copy and comes first; remove it to use this one." >&2
done
