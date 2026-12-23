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
		name="$(sed -n 's/.*name=\(pcn-.*\)/\1/p' "$hublog" | tail -n1)"
		echo "what the system's own resolver finds for $name:" >&2
		dns-sd -G v4 "$name" >&2 & sleep 4; kill $! || true
		echo "as root:" >&2
		sudo "$bin/pcn" setup AAAA-AAAA-AAAA-AAAA --name x >&2 || true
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
