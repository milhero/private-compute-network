#!/bin/sh
# Prepares the WSL distribution that the agent has for itself on Windows. pcn-agent service install runs it
# in there as root, with the folder of the Windows app's settings in PCN_WINDOWS_CONFIG. Safe to run again.
set -eu
export DEBIAN_FRONTEND=noninteractive

cat > /etc/wsl.conf <<'CONF'
[boot]
systemd=true
[interop]
appendWindowsPath=false
[user]
default=root
CONF

need=""
command -v dockerd >/dev/null || need="$need docker.io"
command -v nft >/dev/null || need="$need nftables"
[ -e /etc/ssl/certs/ca-certificates.crt ] || need="$need ca-certificates"
[ -e /usr/bin/unattended-upgrade ] || need="$need unattended-upgrades"
if [ -n "$need" ]; then
	echo "Installing$need"
	apt-get -qq update
	# shellcheck disable=SC2086
	apt-get -qq install -y $need > /var/log/pcn-setup.log 2>&1 || { tail -n 20 /var/log/pcn-setup.log >&2; exit 1; }
fi
# Nobody looks after this system, so it takes security updates by itself.
printf 'APT::Periodic::Update-Package-Lists "1";\nAPT::Periodic::Unattended-Upgrade "1";\n' > /etc/apt/apt.conf.d/20auto-upgrades

# The Windows app finds the agent through a copy of this file.
mkdir -p /etc/systemd/system/pcn-agent.service.d
cat > /etc/systemd/system/pcn-agent.service.d/windows-app.conf <<CONF
[Service]
Environment="PCN_LOCAL_API_COPY=$PCN_WINDOWS_CONFIG/local-api.json"
ReadWritePaths="-$PCN_WINDOWS_CONFIG"
CONF
systemctl daemon-reload
