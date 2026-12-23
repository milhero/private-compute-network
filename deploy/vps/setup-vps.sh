#!/usr/bin/env bash
# One-time setup of the VPS as a pcn agent, run by the owner with sudo. Safe to run again.
#
#   sudo ./setup-vps.sh --bin DIR [--hub-pubkey KEY] [--dry-run]
#
# What it does, nothing else:
#   1. installs pcn-agent and pcn, the service and the job isolation firewall (install-agent.sh)
#   2. prepares the WireGuard tunnel pcn0 that the hub dials from home, and opens its UDP port
#   3. restricts the tunnel: this server may only reach the hub's API through it, the hub
#      cannot reach anything on this server, nothing is routed
#   4. lets the admin user run pcn-agent as pcn, restart the agent, install new binaries from a
#      staging folder and complete the tunnel with the hub's key (pcn-update), without a password;
#      all of it is already possible through the docker group
#
# Options (defaults in brackets):
#   --bin DIR             folder with the Linux pcn-agent and pcn binaries
#   --hub-pubkey KEY      WireGuard public key of the hub; without it the tunnel is prepared only
#   --wg-port PORT        UDP port the hub connects to [51820]
#   --wg-ip IP            this server's tunnel address [10.86.0.2]
#   --hub-wg-ip IP        the hub's tunnel address [10.86.0.1]
#   --hub-port PORT       the hub's API port [7443]
#   --pool CIDR           network pool for job containers [from agent.yml, or 10.213.0.0/16]
#   --admin USER          user allowed to update and restart the agent [$SUDO_USER]
#   --dry-run             only show what would change
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
bin=""
hub_pub=""
wg_port=51820
wg_ip=10.86.0.2
hub_ip=10.86.0.1
hub_port=7443
pool=()
admin="${SUDO_USER:-}"
dry=false
while [[ $# -gt 0 ]]; do
	case "$1" in
		--bin) bin="$2"; shift 2 ;;
		--hub-pubkey) hub_pub="$2"; shift 2 ;;
		--wg-port) wg_port="$2"; shift 2 ;;
		--wg-ip) wg_ip="$2"; shift 2 ;;
		--hub-wg-ip) hub_ip="$2"; shift 2 ;;
		--hub-port) hub_port="$2"; shift 2 ;;
		--pool) pool=(--pool "$2"); shift 2 ;;
		--admin) admin="$2"; shift 2 ;;
		--dry-run) dry=true; shift ;;
		-h | --help) sed -n '2,25p' "$0"; exit 0 ;;
		*) echo "unknown option $1" >&2; exit 2 ;;
	esac
done

ipv4='^([0-9]{1,3}\.){3}[0-9]{1,3}$'
[[ "$wg_ip" =~ $ipv4 && "$hub_ip" =~ $ipv4 ]] || { echo "tunnel addresses must be IPv4" >&2; exit 2; }
[[ "$wg_port" =~ ^[0-9]+$ && "$hub_port" =~ ^[0-9]+$ ]] || { echo "ports must be numbers" >&2; exit 2; }
[[ -z "$hub_pub" || "$hub_pub" =~ ^[A-Za-z0-9+/]{42}[AEIMQUYcgkosw048]=$ ]] || { echo "--hub-pubkey is not a WireGuard key" >&2; exit 2; }
[[ -n "$admin" ]] && id "$admin" >/dev/null 2>&1 || { echo "--admin user missing" >&2; exit 2; }
$dry || [[ $EUID -eq 0 ]] || { echo "run with sudo (or --dry-run)" >&2; exit 1; }

run() {
	if $dry; then echo "would run: $*"; else "$@"; fi
}
put() { # put DEST MODE: writes stdin to DEST if it differs, returns 1 when unchanged
	local tmp
	tmp="$(mktemp)"
	cat > "$tmp"
	if [[ -f "$1" ]] && cmp -s "$tmp" "$1"; then
		rm -f "$tmp"
		echo "unchanged: $1"
		return 1
	fi
	if $dry; then
		echo "would write $1:"
		sed 's/^/    /' "$tmp" | grep -v PrivateKey || true
		rm -f "$tmp"
	else
		install -m "$2" "$tmp" "$1"
		rm -f "$tmp"
		echo "wrote: $1"
	fi
}

echo "== 1. agent"
dryflag=()
$dry && dryflag=(--dry-run)
"$here/../linux/install-agent.sh" --bin "$bin" "${pool[@]}" "${dryflag[@]}"

echo "== 2. tunnel"
if ! command -v wg >/dev/null; then
	run apt-get update
	run apt-get install -y --no-install-recommends wireguard-tools
fi
if [[ ! -f /etc/wireguard/pcn0.key ]]; then
	run install -d -m 0700 /etc/wireguard
	if ! $dry; then
		(umask 077 && wg genkey > /etc/wireguard/pcn0.key)
		wg pubkey < /etc/wireguard/pcn0.key > /etc/wireguard/pcn0.pub
		chmod 0644 /etc/wireguard/pcn0.pub
	fi
	echo "created tunnel key"
fi
echo "the tunnel is completed by pcn-update once the hub's key is known (section 4)"

echo "== 3. tunnel firewall"
if put /etc/pcn-tunnel.nft 0644 <<NFT; then fw_changed=true; else fw_changed=false; fi
#!/usr/sbin/nft -f
# This server may only reach the hub's API through the pcn tunnel. Nothing from the tunnel is
# accepted except replies, and nothing is routed into or out of it.
table inet pcn_tunnel
delete table inet pcn_tunnel
table inet pcn_tunnel {
	chain input {
		type filter hook input priority filter - 5; policy accept;
		iifname "pcn0" ct state established,related accept
		iifname "pcn0" counter drop
	}
	chain output {
		type filter hook output priority filter - 5; policy accept;
		oifname "pcn0" ip daddr $hub_ip tcp dport $hub_port accept
		oifname "pcn0" ct state established,related accept
		oifname "pcn0" counter drop
	}
	chain forward {
		type filter hook forward priority filter - 5; policy accept;
		iifname "pcn0" counter drop
		oifname "pcn0" counter drop
	}
}
NFT
if put /etc/systemd/system/pcn-tunnel-firewall.service 0644 <<'UNIT'; then fw_changed=true; fi
[Unit]
Description=pcn tunnel firewall
Before=wg-quick@pcn0.service
Wants=network-pre.target
After=network-pre.target

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/usr/sbin/nft -f /etc/pcn-tunnel.nft
ExecStop=/usr/sbin/nft delete table inet pcn_tunnel

[Install]
WantedBy=multi-user.target
UNIT
# The tunnel comes up only with the firewall loaded and goes down when it is stopped, also after a
# reboot or when the firewall fails to load.
run install -d -m 0755 /etc/systemd/system/wg-quick@pcn0.service.d
put /etc/systemd/system/wg-quick@pcn0.service.d/pcn.conf 0644 <<'UNIT' || true
[Unit]
Requires=pcn-tunnel-firewall.service
After=pcn-tunnel-firewall.service
UNIT
run systemctl daemon-reload
run systemctl enable pcn-tunnel-firewall.service
if $fw_changed; then run systemctl restart pcn-tunnel-firewall.service; fi
if command -v ufw >/dev/null && ufw status 2>/dev/null | grep -q "Status: active"; then
	if ! ufw status | grep -qE "^$wg_port/udp +ALLOW"; then
		run ufw allow "$wg_port/udp" comment "pcn tunnel from home"
	fi
fi

echo "== 4. admin rights for $admin"
staging="$(getent passwd "$admin" | cut -d: -f6)/pcn-staging"
run install -d -o "$admin" -g "$admin" -m 0755 "$staging"
put /etc/pcn-update.conf 0644 <<CONF || true
STAGING=$staging
WG_IP=$wg_ip
WG_PORT=$wg_port
HUB_IP=$hub_ip
CONF
put /usr/local/sbin/pcn-update 0755 < "$here/../linux/pcn-update" || true
# The staging folder belongs to $admin; never follow a link there while acting as root.
if [[ -L "$staging" ]]; then
	echo "$staging is a symbolic link; refusing to write into it as root" >&2
	exit 1
fi
if [[ -f /etc/wireguard/pcn0.pub ]] && ! $dry; then
	rm -f "$staging/vps-wg.pub"
	install -m 0644 -o "$admin" -g "$admin" /etc/wireguard/pcn0.pub "$staging/vps-wg.pub"
fi
if ! id -nG "$admin" | tr ' ' '\n' | grep -qx docker; then
	echo "note: $admin is not in the docker group. The rule below lets $admin install agent binaries," >&2
	echo "      and the agent talks to Docker, so it gives $admin what the docker group would." >&2
fi
sudoers="$(mktemp)"
cat > "$sudoers" <<SUDO
# pcn: $admin may update and restart the agent. The agent talks to Docker, so this is worth what
# membership in the docker group is worth.
$admin ALL=(pcn) NOPASSWD: /usr/local/bin/pcn-agent
$admin ALL=(root) NOPASSWD: /usr/local/sbin/pcn-update, /usr/bin/systemctl restart pcn-agent, /usr/bin/systemctl start pcn-agent, /usr/bin/systemctl stop pcn-agent
SUDO
if ! $dry; then
	visudo -cf "$sudoers" >/dev/null || { echo "sudoers rule does not parse" >&2; exit 1; }
fi
put /etc/sudoers.d/pcn 0440 < "$sudoers" || true
rm -f "$sudoers"

if [[ -n "$hub_pub" ]]; then
	if $dry; then
		echo "would write $staging/hub-wg.pub and run pcn-update"
	else
		tmp="$(mktemp)"
		printf '%s\n' "$hub_pub" > "$tmp"
		rm -f "$staging/hub-wg.pub"
		install -m 0644 -o "$admin" -g "$admin" "$tmp" "$staging/hub-wg.pub"
		rm -f "$tmp"
		/usr/local/sbin/pcn-update
	fi
fi

echo
echo "== done"
if [[ -f /etc/wireguard/pcn0.pub ]]; then
	echo "tunnel public key of this server: $(cat /etc/wireguard/pcn0.pub)"
fi
echo "binaries for updates (and hub-wg.pub, the hub's tunnel key) go to $staging, then: sudo pcn-update"
