#!/usr/bin/env bash
# Installs the pcn agent on a Mac with Apple silicon and macOS 26 or later. Run it as the user the
# agent should run as (not with sudo); it asks for the admin password for the system parts:
#   - pcn and pcn-agent go to /usr/local/bin
#   - the pf anchor com.apple/pcn keeps job containers off private networks and off this Mac;
#     a LaunchDaemon (pcn.isolation) keeps it loaded and adds a rule for each job network
#   - a LaunchAgent (pcn.agent) runs the agent while the user is logged in
# Apple container (https://github.com/apple/container) must be installed and started first.
# pcn-agent service install runs this script.
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
bin="" pool="" pool6="" prefix="/usr/local/bin" copy=true dry=false

usage() {
	cat <<USAGE
usage: $0 --bin DIR [--in-place] [--pool CIDR] [--pool6 CIDR] [--dry-run]
  --bin DIR     folder with pcn and pcn-agent built for darwin/arm64
  --in-place    use them where they are, for example where Homebrew put them
  --pool CIDR   IPv4 range for job networks, /16 to /24 (from agent.yml, or 10.213.0.0/16)
  --pool6 CIDR  IPv6 range for job networks (from agent.yml, or fd00:7063:6e00::/48)
  --dry-run     show what would be done
USAGE
	exit 2
}

while [[ $# -gt 0 ]]; do
	case "$1" in
		--bin) bin="$2"; shift 2 ;;
		--in-place) copy=false; shift ;;
		--pool) pool="$2"; shift 2 ;;
		--pool6) pool6="$2"; shift 2 ;;
		--dry-run) dry=true; shift ;;
		*) usage ;;
	esac
done
[[ -n "$bin" ]] || usage
[[ "$(id -u)" != 0 ]] || { echo "run this as your own user, not with sudo" >&2; exit 1; }

# The firewall holds back only what comes from the ranges it was made for, so both have to agree.
settings="${PCN_HOME:-$HOME/Library/Application Support/Private Compute Network}/config/agent.yml"
range() { # range KEY GIVEN DEFAULT
	local used
	used="$(sed -n "s/^$1: *[\"']\{0,1\}\([0-9a-fA-F:./]*\).*/\1/p" "$settings" 2>/dev/null || true)"
	if [[ -n "$2" && -n "$used" && "$2" != "$used" ]]; then
		echo "job networks are in $used; to move them, change $1 in $settings to $2 first" >&2
		exit 1
	fi
	used="${2:-$used}"
	echo "${used:-$3}"
}
pool="$(range network_pool "$pool" 10.213.0.0/16)"
pool6="$(range network_pool_v6 "$pool6" fd00:7063:6e00::/48)"

run() {
	if $dry; then echo "would run: $*"; else "$@"; fi
}
# restart DOMAIN LABEL PLIST [sudo]: launchctl does not wait for a service that is still ending its jobs, and
# refuses to start it again until it is gone.
restart() {
	local domain="$1" label="$2" plist="$3" as="${4:-}"
	if $dry; then
		echo "would run: ${as:+$as }launchctl bootout $domain/$label"
		echo "would run: ${as:+$as }launchctl bootstrap $domain $plist"
		return
	fi
	$as launchctl bootout "$domain/$label" 2>/dev/null || true
	for _ in $(seq 60); do
		launchctl print "$domain/$label" >/dev/null 2>&1 || break
		sleep 1
	done
	for _ in 1 2 3 4; do
		$as launchctl bootstrap "$domain" "$plist" 2>/dev/null && return
		sleep 1
	done
	$as launchctl bootstrap "$domain" "$plist"
}
# put FILE MODE: writes stdin to a root-owned file.
put() {
	local tmp
	tmp="$(mktemp)"
	cat > "$tmp"
	if $dry; then
		echo "would write $1:"
		sed 's/^/    /' "$tmp"
	else
		sudo install -m "$2" -o root -g wheel "$tmp" "$1"
	fi
	rm -f "$tmp"
}

echo "== 0. checks"
[[ "$(uname -m)" == arm64 ]] || { echo "Apple container needs Apple silicon" >&2; exit 1; }
major="$(sw_vers -productVersion | cut -d. -f1)"
(( major >= 26 )) || { echo "macOS 26 or later is needed for job networks (found $(sw_vers -productVersion))" >&2; exit 1; }
for b in pcn pcn-agent; do
	[[ -x "$bin/$b" ]] || { echo "$bin/$b missing" >&2; exit 1; }
	file "$bin/$b" | grep -q "Mach-O 64-bit executable arm64" || { echo "$bin/$b is not a macOS arm64 binary" >&2; exit 1; }
done
if ! command -v container >/dev/null; then
	echo "Apple container is not installed; get the signed installer from https://github.com/apple/container/releases" >&2
	exit 1
fi
# The agent reads the addresses of containers from it, in the form that 1.6 and later print.
found="$(container --version 2>/dev/null | sed -nE 's/.*[^0-9]([0-9]+\.[0-9]+)\.[0-9]+.*/\1/p' | head -1)"
if [[ -n "$found" ]] && (( ${found%.*} < 1 || (${found%.*} == 1 && ${found#*.} < 6) )); then
	echo "Apple container 1.6 or later is needed (found $found); get it from https://github.com/apple/container/releases" >&2
	exit 1
fi
if ! container system status >/dev/null 2>&1; then
	echo "Apple container is not running; start it with: container system start" >&2
	exit 1
fi
if [[ ! "$pool" =~ ^([0-9]+)\.([0-9]+)\.([0-9]+)\.([0-9]+)/([0-9]+)$ ]]; then
	echo "--pool must look like 10.213.0.0/16" >&2
	exit 1
fi
o1="${BASH_REMATCH[1]}" o2="${BASH_REMATCH[2]}" o3="${BASH_REMATCH[3]}" bits="${BASH_REMATCH[5]}"
(( bits >= 16 && bits <= 24 )) || { echo "--pool must be between /16 and /24" >&2; exit 1; }
echo "ok: macOS $(sw_vers -productVersion), $(container --version 2>/dev/null | head -1)"

echo "== 1. programs"
if $copy; then
	run sudo install -d -m 0755 "$prefix"
	for b in pcn pcn-agent; do
		run sudo install -m 0755 -o root -g wheel "$bin/$b" "$prefix/$b"
	done
else
	prefix="$(cd "$bin" && pwd)"
	echo "using $prefix"
fi

echo "== 2. network isolation"
# One pass rule per /24, so a job reaches its own services but no other job's network. The
# network's broadcast address goes to this Mac as well, so it is blocked first.
same=""
count=$(( 1 << (24 - bits) ))
for (( i = 0; i < count; i++ )); do
	third=$(( (o3 & ~(count - 1)) + i ))
	net="$o1.$o2.$third.0/24"
	same+="block in quick inet from $net to $o1.$o2.$third.255"$'\n'
	same+="pass in quick inet from $net to $net"$'\n'
done
anchor="$(sed -e "s|@POOL@|$pool|g" -e "s|@POOL6@|$pool6|g" "$here/pcn-isolation.pf.in")"
anchor="${anchor/@SAME_NETWORK@/${same%$'\n'}}"
if ! $dry; then
	tmp="$(mktemp)"
	printf '%s\n' "$anchor" > "$tmp"
	sudo pfctl -n -a com.apple/pcn -f "$tmp" 2>&1 | grep -v ALTQ || true
	rm -f "$tmp"
fi
printf '%s\n' "$anchor" | put /etc/pf.anchors/pcn 0644
run sudo install -d -m 0755 -o root -g wheel /usr/local/libexec
sed -e "s|@POOL@|$pool|g" "$here/pcn-isolation.in" | put /usr/local/libexec/pcn-isolation 0755
put /Library/LaunchDaemons/pcn.isolation.plist 0644 < "$here/pcn.isolation.plist"
restart system pcn.isolation /Library/LaunchDaemons/pcn.isolation.plist sudo

echo "== 3. agent service"
agents="$HOME/Library/LaunchAgents"
logs="$HOME/Library/Logs"
plist="$agents/pcn.agent.plist"
content="$(sed -e "s|@BIN@|$prefix|g" -e "s|@LOG@|$logs/pcn-agent.log|g" "$here/pcn.agent.plist.in")"
if $dry; then
	echo "would write $plist"
else
	mkdir -p "$agents" "$logs"
	printf '%s\n' "$content" > "$plist"
fi
restart "gui/$(id -u)" pcn.agent "$plist"
conf="${PCN_HOME:-$HOME/Library/Application Support/Private Compute Network}/config/agent.crt"
if [[ -f "$conf" ]]; then
	echo "agent (re)started; check with: pcn-agent check"
else
	echo "the agent starts to work once this Mac has joined a network"
fi
echo "== done"
