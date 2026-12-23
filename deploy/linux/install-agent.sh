#!/usr/bin/env bash
# Installs or updates the pcn agent on a Linux machine with Docker (a computer, a server or WSL2).
# Run as root. Safe to run again: it only changes what differs.
#
#   install-agent.sh --bin DIR [--pool 10.213.0.0/16] [--dry-run]
#
# DIR holds pcn-agent and pcn for this machine (make build puts them in dist/linux-<arch>/).
# Enrollment is a separate step, see docs/setup.md.
set -euo pipefail

bin=""
pool="10.213.0.0/16"
dry=false
while [[ $# -gt 0 ]]; do
	case "$1" in
		--bin) bin="$2"; shift 2 ;;
		--pool) pool="$2"; shift 2 ;;
		--dry-run) dry=true; shift ;;
		*) echo "unknown option $1" >&2; exit 2 ;;
	esac
done
here="$(cd "$(dirname "$0")" && pwd)"
[[ -n "$bin" && -x "$bin/pcn-agent" && -x "$bin/pcn" ]] || { echo "--bin must point at pcn-agent and pcn" >&2; exit 2; }
[[ "$pool" =~ ^10\.[0-9]{1,3}\.0\.0/16$ ]] || { echo "--pool must be a 10.x.0.0/16 network" >&2; exit 2; }
$dry || [[ $EUID -eq 0 ]] || { echo "run as root (or with --dry-run)" >&2; exit 1; }

run() {
	if $dry; then echo "would run: $*"; else "$@"; fi
}

# install_file SRC DEST MODE: copies only when the content differs.
install_file() {
	if [[ -f "$2" ]] && cmp -s "$1" "$2"; then
		echo "unchanged: $2"
		return 1
	fi
	run install -m "$3" "$1" "$2"
	echo "installed: $2"
}

command -v docker >/dev/null || { echo "Docker is not installed" >&2; exit 1; }
command -v nft >/dev/null || { echo "nftables (nft) is not installed" >&2; exit 1; }
if docker network ls --format '{{.Name}} {{.ID}}' >/dev/null 2>&1; then
	for net in $(docker network ls -q); do
		# Job and probe networks of the agent itself live in the pool by design.
		[[ "$(docker network inspect -f '{{index .Labels "pcn.managed"}}' "$net")" == true ]] && continue
		sub="$(docker network inspect -f '{{range .IPAM.Config}}{{.Subnet}} {{end}}' "$net")"
		for s in $sub; do
			if [[ "$s" == "${pool%%.0.0/16}".* ]]; then
				echo "Docker network $net already uses $s inside $pool; choose another --pool" >&2
				exit 1
			fi
		done
	done
fi

# A user of that name that this installer did not create (a person's account, say) must not be
# reused: it would get the service's rights.
own_user() { # own_user NAME: fails unless NAME is missing or a service account with home /var/lib/pcn
	local entry home shell
	entry="$(getent passwd "$1")" || return 0
	home="$(cut -d: -f6 <<<"$entry")" shell="$(cut -d: -f7 <<<"$entry")"
	if [[ "$home" != /var/lib/pcn ]] || [[ "$shell" != */nologin && "$shell" != /bin/false ]]; then
		echo "a user $1 already exists (home $home, shell $shell) and was not made by this installer;" >&2
		echo "remove or rename it first" >&2
		exit 1
	fi
}
own_user pcn
if ! id pcn >/dev/null 2>&1; then
	run useradd --system --home-dir /var/lib/pcn --no-create-home --shell /usr/sbin/nologin pcn
	echo "created user pcn"
fi
if ! id -nG pcn 2>/dev/null | grep -qw docker; then
	run usermod -aG docker pcn
	echo "added pcn to group docker"
fi

changed=false
install_file "$bin/pcn-agent" /usr/local/bin/pcn-agent 0755 && changed=true
install_file "$bin/pcn" /usr/local/bin/pcn 0755 || true

# The agent writes its key, certificate and settings here during enrollment, before the service
# ever starts, so the folders must exist and belong to pcn already.
for d in /etc/pcn /var/lib/pcn; do
	if [[ ! -d "$d" ]] || [[ "$(stat -c %U "$d")" != pcn ]]; then
		run install -d -o pcn -g pcn -m 0700 "$d"
	fi
done

tmp="$(mktemp)"
trap 'rm -f "$tmp"' EXIT
sed "s|@POOL@|$pool|g" "$here/pcn-isolation.nft.in" > "$tmp"
if [[ $EUID -eq 0 ]]; then
	nft -c -f "$tmp" || { echo "isolation rules do not parse" >&2; exit 1; }
fi
fw=false
install_file "$tmp" /etc/pcn-isolation.nft 0644 && fw=true
install_file "$here/pcn-isolation.service" /etc/systemd/system/pcn-isolation.service 0644 && fw=true
install_file "$here/pcn-agent.service" /etc/systemd/system/pcn-agent.service 0644 && changed=true
# A virtual machine (a server, WSL2) does not go to sleep by itself.
if [[ -d /etc/polkit-1/rules.d ]] && ! systemd-detect-virt -q; then
	install_file "$here/pcn-awake.rules" /etc/polkit-1/rules.d/50-pcn-awake.rules 0644 || true
fi
if [[ -f "$here/../../docs/setup.md" ]]; then
	[[ -d /usr/local/share/doc/pcn ]] || run install -d -m 0755 /usr/local/share/doc/pcn
	install_file "$here/../../docs/setup.md" /usr/local/share/doc/pcn/setup.md 0644 || true
fi

run systemctl daemon-reload
run systemctl enable pcn-isolation.service pcn-agent.service
if $fw; then
	run systemctl restart pcn-isolation.service
fi
run systemctl is-active --quiet pcn-isolation.service || run systemctl start pcn-isolation.service

if [[ -f /etc/pcn/agent.yml ]]; then
	if $changed; then run systemctl restart pcn-agent.service; fi
	run systemctl start pcn-agent.service
	echo "agent running; check with: systemctl status pcn-agent"
else
	echo
	echo "Not enrolled yet. On the hub: pcn-hub code --name <device> --roles agent (agent,operator on a PC with the tray app)"
	poolflag=""
	[[ "$pool" == 10.213.0.0/16 ]] || poolflag=" --pool $pool"
	echo "Then here: sudo -u pcn pcn-agent enroll --hub URL --name NAME --code CODE --ca FINGERPRINT$poolflag"
	echo "and: systemctl start pcn-agent"
fi
