#!/usr/bin/env bash
# Installs or updates the pcn hub inside its own container (Debian). Run as root. Safe to run again.
#
#   install-hub.sh --bin DIR --lan-ip IP --lan-net CIDR --vps-endpoint HOST:PORT [--vps-pubkey KEY]
#
# What it does:
#   1. installs pcn-hub as a service under its own user, creates CA and server certificate once
#   2. builds the WireGuard tunnel pcn0 to the VPS (this side dials, so nothing opens at home)
#   3. firewall: the API port only from the home network and from the VPS through the tunnel,
#      SSH only from the home network, nothing reachable from the VPS but the API, no routing
#   4. automatic security updates
#   5. SSH with keys only, once root has a key
#
# Options (defaults in brackets):
#   --bin DIR             folder with the Linux pcn-hub binary
#   --lan-ip IP           this container's address in the home network
#   --lan-net CIDR        the home network, e.g. 192.168.178.0/24 (FRITZ!Box VPN clients are inside it)
#   --vps-endpoint H:P    public address and WireGuard port of the VPS
#   --vps-pubkey KEY      WireGuard public key of the VPS; without it the tunnel is prepared only
#   --wg-ip IP            this side's tunnel address [10.86.0.1]
#   --vps-wg-ip IP        the VPS's tunnel address [10.86.0.2]
#   --port PORT           API port [7443]
#   --blob-quota SIZE     space for snapshots, toolboxes and results [40G]
#   --dry-run             only show what would change
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
bin=""
lan_ip=""
lan_net=""
vps_endpoint=""
vps_pub=""
wg_ip=10.86.0.1
vps_ip=10.86.0.2
port=7443
quota=40G
dry=false
while [[ $# -gt 0 ]]; do
	case "$1" in
		--bin) bin="$2"; shift 2 ;;
		--lan-ip) lan_ip="$2"; shift 2 ;;
		--lan-net) lan_net="$2"; shift 2 ;;
		--vps-endpoint) vps_endpoint="$2"; shift 2 ;;
		--vps-pubkey) vps_pub="$2"; shift 2 ;;
		--wg-ip) wg_ip="$2"; shift 2 ;;
		--vps-wg-ip) vps_ip="$2"; shift 2 ;;
		--port) port="$2"; shift 2 ;;
		--blob-quota) quota="$2"; shift 2 ;;
		--dry-run) dry=true; shift ;;
		-h | --help) sed -n '2,24p' "$0"; exit 0 ;;
		*) echo "unknown option $1" >&2; exit 2 ;;
	esac
done

ipv4='^([0-9]{1,3}\.){3}[0-9]{1,3}$'
[[ -x "$bin/pcn-hub" ]] || { echo "--bin must point at pcn-hub" >&2; exit 2; }
[[ "$lan_ip" =~ $ipv4 ]] || { echo "--lan-ip is required" >&2; exit 2; }
[[ "$lan_net" =~ ^([0-9]{1,3}\.){3}[0-9]{1,3}/[0-9]{1,2}$ ]] || { echo "--lan-net is required" >&2; exit 2; }
[[ "$vps_endpoint" =~ ^[A-Za-z0-9.-]+:[0-9]+$ ]] || { echo "--vps-endpoint must be host:port" >&2; exit 2; }
[[ -z "$vps_pub" || "$vps_pub" =~ ^[A-Za-z0-9+/]{42}[AEIMQUYcgkosw048]=$ ]] || { echo "--vps-pubkey is not a WireGuard key" >&2; exit 2; }
[[ "$wg_ip" =~ $ipv4 && "$vps_ip" =~ $ipv4 && "$port" =~ ^[0-9]+$ ]] || { echo "bad tunnel settings" >&2; exit 2; }
$dry || [[ $EUID -eq 0 ]] || { echo "run as root (or with --dry-run)" >&2; exit 1; }

run() {
	if $dry; then echo "would run: $*"; else "$@"; fi
}
put() { # put DEST MODE [OWNER [CHECK]]: writes stdin to DEST if it differs, returns 1 when unchanged.
	# CHECK is a command run on the new content first; the file is not touched if it fails.
	local tmp
	tmp="$(mktemp)"
	cat > "$tmp"
	if [[ -n "${4:-}" ]] && ! $dry && ! $4 "$tmp"; then
		rm -f "$tmp"
		echo "refusing to write $1: check failed" >&2
		exit 1
	fi
	if [[ -f "$1" ]] && cmp -s "$tmp" "$1"; then
		rm -f "$tmp"
		echo "unchanged: $1"
		return 1
	fi
	if $dry; then
		echo "would write $1"
		rm -f "$tmp"
	else
		install -m "$2" ${3:+-o "$3" -g "$3"} "$tmp" "$1"
		rm -f "$tmp"
		echo "wrote: $1"
	fi
}

echo "== packages"
need=()
for p in wireguard-tools nftables unattended-upgrades ca-certificates; do
	dpkg -s "$p" >/dev/null 2>&1 || need+=("$p")
done
if [[ ${#need[@]} -gt 0 ]]; then
	run apt-get update
	run apt-get install -y --no-install-recommends "${need[@]}"
fi

echo "== 1. hub"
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
own_user pcn-hub
if ! id pcn-hub >/dev/null 2>&1; then
	run useradd --system --home-dir /var/lib/pcn --no-create-home --shell /usr/sbin/nologin pcn-hub
fi
run install -d -o pcn-hub -g pcn-hub -m 0750 /etc/pcn
run install -d -o pcn-hub -g pcn-hub -m 0750 /var/lib/pcn
changed=false
put /usr/local/bin/pcn-hub 0755 < "$bin/pcn-hub" && changed=true
put /etc/systemd/system/pcn-hub.service 0644 < "$here/pcn-hub.service" && changed=true
if [[ -f "$here/../../docs/setup.md" ]]; then
	run install -d -m 0755 /usr/local/share/doc/pcn
	put /usr/local/share/doc/pcn/setup.md 0644 < "$here/../../docs/setup.md" || true
fi
if [[ ! -f /etc/pcn/hub.yml ]]; then
	run runuser -u pcn-hub -- /usr/local/bin/pcn-hub --config /etc/pcn/hub.yml init \
		--hosts "$lan_ip,$wg_ip" --listen ":$port" --data-dir /var/lib/pcn --blob-quota "$quota"
fi
run systemctl daemon-reload
run systemctl enable pcn-hub.service
if $changed; then run systemctl restart pcn-hub.service; fi

echo "== 2. tunnel"
if [[ ! -f /etc/wireguard/pcn0.key ]]; then
	run install -d -m 0700 /etc/wireguard
	if ! $dry; then
		(umask 077 && wg genkey > /etc/wireguard/pcn0.key)
		wg pubkey < /etc/wireguard/pcn0.key > /etc/wireguard/pcn0.pub
		chmod 0644 /etc/wireguard/pcn0.pub
	fi
fi
if [[ -n "$vps_pub" ]]; then
	key="$(cat /etc/wireguard/pcn0.key 2>/dev/null || echo '<new key>')"
	if put /etc/wireguard/pcn0.conf 0600 <<CONF; then tunnel_changed=true; else tunnel_changed=false; fi
# pcn tunnel to the VPS. This side dials out; the VPS may only reach the hub's API through it.
[Interface]
Address = $wg_ip/32
PrivateKey = $key

[Peer]
PublicKey = $vps_pub
Endpoint = $vps_endpoint
AllowedIPs = $vps_ip/32
PersistentKeepalive = 25
CONF
	run systemctl enable wg-quick@pcn0.service
else
	echo "tunnel prepared; run again with --vps-pubkey"
fi

echo "== 3. firewall"
nft_check() { nft -c -f "$1"; }
if put /etc/nftables.conf 0644 "" nft_check <<NFT; then fw_changed=true; else fw_changed=false; fi
#!/usr/sbin/nft -f
# pcn hub. Reachable: the API from the home network and from the VPS through the tunnel, SSH from
# the home network. The tunnel carries nothing else in either direction. No routing.
flush ruleset
table inet filter {
	chain input {
		type filter hook input priority filter; policy drop;
		iif "lo" accept
		ct state invalid drop
		ct state established,related accept
		iifname "pcn0" ip saddr $vps_ip tcp dport $port accept
		iifname "pcn0" counter drop
		ip saddr $lan_net tcp dport $port accept
		ip saddr $lan_net tcp dport 22 accept
		ip saddr $lan_net icmp type echo-request accept
		icmpv6 type { nd-neighbor-solicit, nd-neighbor-advert, nd-router-advert } accept
		counter drop
	}
	chain forward {
		type filter hook forward priority filter; policy drop;
	}
	chain output {
		type filter hook output priority filter; policy accept;
		oifname "pcn0" ct state established,related accept
		oifname "pcn0" counter drop
	}
}
NFT
run systemctl enable nftables.service
if $fw_changed; then
	run systemctl restart nftables.service
fi
# The tunnel comes up only once the firewall is loaded, also after a reboot.
run install -d -m 0755 /etc/systemd/system/wg-quick@pcn0.service.d
if put /etc/systemd/system/wg-quick@pcn0.service.d/pcn.conf 0644 <<'UNIT'; then run systemctl daemon-reload; fi
[Unit]
Requires=nftables.service
After=nftables.service
UNIT
if ${tunnel_changed:-false}; then run systemctl restart wg-quick@pcn0.service; fi

echo "== 4. updates"
put /etc/apt/apt.conf.d/20auto-upgrades 0644 <<'APT' || true
APT::Periodic::Update-Package-Lists "1";
APT::Periodic::Unattended-Upgrade "1";
APT
run systemctl enable --now unattended-upgrades.service

echo "== 5. ssh"
if [[ -s /root/.ssh/authorized_keys ]] && command -v sshd >/dev/null; then
	if put /etc/ssh/sshd_config.d/10-pcn.conf 0644 <<'SSH'; then
# pcn hub: log in with a key only.
PasswordAuthentication no
KbdInteractiveAuthentication no
SSH
		# sshd -t wants its runtime folder, which is missing while only ssh.socket is active.
		run install -d -m 0755 /run/sshd
		run sshd -t
		run systemctl try-restart ssh.service
	fi
else
	echo "no key for root yet; password login left as it is"
fi

echo
echo "== done"
[[ -f /etc/wireguard/pcn0.pub ]] && echo "tunnel public key of the hub: $(cat /etc/wireguard/pcn0.pub)"
if [[ -f /etc/pcn/ca/ca.crt ]] && ! $dry; then
	echo "devices join with codes from: runuser -u pcn-hub -- pcn-hub code --name NAME --roles agent"
fi
