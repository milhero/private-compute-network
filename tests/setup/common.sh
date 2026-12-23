# What the setup tests share. The first computer's identity is where $first points, empty for the user's own.
work="$(mktemp -d)"
first=""

step() { echo; echo "== $*"; }
fail() {
	echo "FAILED: $*" >&2
	if [[ "$(uname)" == Linux ]]; then
		journalctl --user -u pcn-hub --no-pager -n 30 >&2 || true
		sudo journalctl -u pcn-agent --no-pager -n 30 >&2 || true
	elif [[ -n "${hublog:-}" ]]; then
		tail -n 30 "$hublog" >&2 || true
	fi
	if [[ "$(uname)" == Darwin ]]; then
		config="$HOME/Library/Application Support/Private Compute Network/config/hub/hub.yml"
		find_hub() { echo "$1:" >&2; PCN_HOME="$work/$RANDOM" "$bin/pcn" setup AAAA-AAAA-AAAA-AAAA --name x >&2 || true
			sudo env PCN_HOME="$work/$RANDOM" "$bin/pcn" setup AAAA-AAAA-AAAA-AAAA --name x >&2 || true; }
		sudo log show --last 2m --style compact 2>/dev/null | grep -i "pcn" | grep -iE "local.?network|denied|privacy|nehelper" | tail -n 15 >&2 || true
		sudo launchctl bootout system/pcn.hub; sleep 2
		"$bin/pcn-hub" --config "$config" serve --log "$work/user.log" & sleep 2
		find_hub "hub started from the shell, asked as the user and as root"
		kill $!; sleep 1
		sudo "$bin/pcn-hub" --config "$config" serve --log "$work/root.log" & sleep 2
		netstat -anv -p udp | grep 5353 >&2 || true
		netstat -g | grep -B1 -A1 "224.0.0.251" >&2 || true
		find_hub "hub as root"
		sudo killall pcn-hub || true
	fi
	exit 1
}

# let_in PURPOSE NAME [HOME]: invites this account as another computer and confirms the number it shows.
let_in() {
	local log="$work/$2.log" code number="" pid
	code="$(PCN_HOME="$first" pcn invite --for "$1" | grep -oE '[0-9A-Z]{4}(-[0-9A-Z]{4}){3}' | head -n1)"
	PCN_HOME="${3:-}" pcn setup "$code" --name "$2" > "$log" 2>&1 &
	pid=$!
	for _ in $(seq 180); do
		number="$(grep -oE '^  [0-9]{3} [0-9]{3}' "$log" || true)"
		[[ -z "$number" ]] && kill -0 "$pid" 2>/dev/null || break
		sleep 1
	done
	[[ -n "$number" ]] || { cat "$log"; fail "$2 shows no number"; }
	PCN_HOME="$first" pcn confirm "$number"
	wait "$pid" || { cat "$log"; fail "$2 did not get in"; }
	cat "$log"
}
