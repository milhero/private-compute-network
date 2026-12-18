#!/usr/bin/env bash
# Creates the unprivileged Debian container for the pcn hub on a Proxmox host. Run as root on the
# host. It only creates and starts the container; install-hub.sh then runs inside it.
#
#   create-hub-lxc.sh --ctid N --ip IP/PREFIX --gw IP [options] [--dry-run]
#
# Options (defaults in brackets):
#   --ctid N              container ID
#   --hostname NAME       [pcn-hub]
#   --ip IP/PREFIX        fixed address in the home network, outside the DHCP range
#   --gw IP               gateway (the router)
#   --bridge NAME         [vmbr0]
#   --storage NAME        storage for the root disk [local-lvm]
#   --disk GB             root disk; holds blobs, so quota plus some room [50]
#   --memory MB           [1024]
#   --cores N             [2]
#   --template NAME       template from `pveam available`; empty: newest Debian standard for
#                         the host's architecture
#   --ssh-key FILE        public key allowed to log in as root (for setup and updates)
#   --dry-run             only show what would happen
set -euo pipefail

ctid=""
hostname=pcn-hub
ip=""
gw=""
bridge=vmbr0
storage=local-lvm
disk=50
memory=1024
cores=2
template=""
sshkey=""
dry=false
while [[ $# -gt 0 ]]; do
	case "$1" in
		--ctid) ctid="$2"; shift 2 ;;
		--hostname) hostname="$2"; shift 2 ;;
		--ip) ip="$2"; shift 2 ;;
		--gw) gw="$2"; shift 2 ;;
		--bridge) bridge="$2"; shift 2 ;;
		--storage) storage="$2"; shift 2 ;;
		--disk) disk="$2"; shift 2 ;;
		--memory) memory="$2"; shift 2 ;;
		--cores) cores="$2"; shift 2 ;;
		--template) template="$2"; shift 2 ;;
		--ssh-key) sshkey="$2"; shift 2 ;;
		--dry-run) dry=true; shift ;;
		-h | --help) sed -n '2,20p' "$0"; exit 0 ;;
		*) echo "unknown option $1" >&2; exit 2 ;;
	esac
done
[[ "$ctid" =~ ^[0-9]+$ ]] || { echo "--ctid is required" >&2; exit 2; }
[[ "$ip" =~ ^([0-9]{1,3}\.){3}[0-9]{1,3}/[0-9]{1,2}$ ]] || { echo "--ip must be IP/PREFIX" >&2; exit 2; }
[[ "$gw" =~ ^([0-9]{1,3}\.){3}[0-9]{1,3}$ ]] || { echo "--gw is required" >&2; exit 2; }
command -v pct >/dev/null || { echo "not a Proxmox host" >&2; exit 1; }
[[ $EUID -eq 0 ]] || { echo "run as root" >&2; exit 1; }
if pct status "$ctid" >/dev/null 2>&1; then
	echo "container $ctid exists already; nothing to do" >&2
	exit 0
fi
run() {
	if $dry; then echo "would run: $*"; else "$@"; fi
}

addr="${ip%/*}"
if ping -c 1 -W 1 "$addr" >/dev/null 2>&1; then
	echo "$addr answers already; pick a free address" >&2
	exit 1
fi

# WireGuard lives in the host kernel; the container only creates its interface.
if ! lsmod | grep -q '^wireguard'; then
	run modprobe wireguard
fi
if [[ ! -f /etc/modules-load.d/wireguard.conf ]]; then
	$dry || echo wireguard > /etc/modules-load.d/wireguard.conf
fi

run pveam update >/dev/null
if [[ -z "$template" ]]; then
	# The list holds templates for several architectures; only the host's own will run.
	arch="$(dpkg --print-architecture)"
	template="$(pveam available --section system | awk '{print $2}' |
		grep -E "^debian-[0-9]+-standard_.*_${arch}\.tar" | sort -V | tail -n1 || true)"
fi
[[ -n "$template" ]] || { echo "no Debian template found for this host" >&2; exit 1; }
tstore="$(pvesm status --content vztmpl | awk 'NR>1 {print $1; exit}')"
if ! pveam list "$tstore" | grep -q "$template"; then
	run pveam download "$tstore" "$template"
fi

# Nesting stays off: the hub runs no containers itself. systemd 257 in Debian 13 then lists
# tmp.mount, run-lock.mount and dev-mqueue.mount as failed, which does not affect the hub.
args=(
	"$ctid" "$tstore:vztmpl/$template"
	--hostname "$hostname"
	--unprivileged 1
	--features nesting=0
	--cores "$cores" --memory "$memory" --swap 512
	--rootfs "$storage:$disk"
	--net0 "name=eth0,bridge=$bridge,ip=$ip,gw=$gw,firewall=0"
	--onboot 1 --startup order=2
	--description "pcn hub"
)
[[ -n "$sshkey" ]] && args+=(--ssh-public-keys "$sshkey")
run pct create "${args[@]}"
run pct start "$ctid"
echo "container $ctid ($hostname, $ip) is running."
echo "next: copy deploy/ and the pcn-hub binary into it and run deploy/hub/install-hub.sh"
echo "  pct push $ctid pcn-hub /root/pcn/bin/pcn-hub --perms 0755   (and the deploy folder)"
