#!/usr/bin/env bash
# Sets up a network on this machine the way a person does, runs jobs in it and takes it away again: the
# hub and the commands in the user's account, the agent as a service. It installs services and firewall
# rules, so it runs on throwaway machines only, such as those of the CI.
#
#   CI=true tests/setup/linux.sh DIR            DIR holds pcn, pcn-agent and pcn-hub
#   CI=true tests/setup/linux.sh --package DEB  installs, updates and removes that package
set -euo pipefail

[[ "${CI:-}" == true ]] || { echo "this changes the machine it runs on; see the first lines of $0" >&2; exit 2; }
package=""
if [[ "$1" == --package ]]; then
	package="$(realpath "$2")"
	sudo apt-get install -y "$package"
	bin=/usr/bin
else
	bin="$(cd "$1" && pwd)"
fi
here="$(cd "$(dirname "$0")" && pwd)"
export PATH="$bin:$PATH" XDG_RUNTIME_DIR="/run/user/$(id -u)"

. "$here/common.sh"

sudo loginctl enable-linger "$USER"
for _ in $(seq 20); do [[ -S "$XDG_RUNTIME_DIR/bus" ]] && break; sleep 1; done

step "first computer"
first=""
pcn setup --new --for both --name box | tee "$work/box.log"
grep -q "isolation: ok" "$work/box.log" || fail "the isolation is not verified"
grep -q "the agent is running" "$work/box.log" || fail "the agent did not start by itself"
grep -q "box works" "$work/box.log" || fail "the first job did not run"
sudo pcn-agent service install | tee "$work/again"
grep -q "^installed:" "$work/again" && fail "a second install changed something"

step "computer that sends jobs"
let_in send laptop "$work/laptop"
PCN_HOME="$work/laptop" pcn hello box
pcn devices

step "jobs"
mkdir "$work/project" && cd "$work/project" && git init -q
# The address of this machine on its network: a job must reach the internet, but not this.
mine="$(ip -4 route get 1.1.1.1 | grep -oE 'src [0-9.]+' | cut -d' ' -f2)"
python3 -m http.server 8099 --bind 0.0.0.0 > /dev/null 2>&1 &
server=$!
trap 'kill "$server" 2>/dev/null' EXIT
cat > .pcn.yml <<YML
version: 1
jobs:
  reach:
    image: curlimages/curl:latest
    run: |
      curl -fsS --max-time 20 -o /dev/null https://example.com
      ! curl -fsS --max-time 5 -o /dev/null http://$mine:8099
YML
curl -fsS --max-time 5 --retry 10 --retry-connrefused --retry-delay 1 -o /dev/null "http://$mine:8099" || fail "the test's own server does not answer"
pcn run reach --wait --no-fallback || fail "a job reaches too much or too little"
cd /

step "after a restart of the services"
sudo systemctl restart pcn-agent
systemctl --user restart pcn-hub
pcn hello box

if [[ -n "$package" ]]; then
	step "update"
	running() { systemctl show -p MainPID --value pcn-agent; systemctl --user show -p MainPID --value pcn-hub; }
	before="$(running)"
	sudo apt-get install -y --reinstall "$package"
	pcn hello box
	after="$(running)"
	[[ -z "$(comm -12 <(sort <<<"$before") <(sort <<<"$after"))" ]] || fail "a service still runs the earlier program: $before, now $after"
fi

step "other addresses for the jobs"
sudo sed -i 's|^network_pool: .*|network_pool: 10.214.0.0/16|' /etc/pcn/agent.yml
sudo pcn-agent service install
[[ "$(sudo nft list table inet pcn_isolation)" == *"ip saddr 10.214.0.0/16"* ]] || fail "the firewall does not follow agent.yml"
sudo pcn-agent service install --pool 10.215.0.0/16 && fail "the firewall would cover other addresses than the jobs use"
sudo systemctl restart pcn-agent
pcn hello box
(cd "$work/project" && pcn run reach --wait --no-fallback) || fail "a job reaches too much or too little on other addresses"

step "removal"
docker run -d --label pcn.managed=true debian:stable-slim sleep 600 # as if a job had been cut off
sudo pcn-agent service uninstall
grep -q . /etc/systemd/system/pcn-* 2>/dev/null && fail "a service stayed"
sudo nft list table inet pcn_isolation 2>/dev/null && fail "the firewall rules stayed"
sudo "$here/../../deploy/check-leftovers.sh" || fail "something stayed"

step "a computer that runs jobs and sends them joins"
# This machine once more, as if it were another one: without identities, but the first may still invite.
mkdir -p "$work/first/config"
mv ~/.config/pcn/client.* ~/.config/pcn/ca.crt "$work/first/config/"
sudo rm -rf /etc/pcn /var/lib/pcn
first="$work/first"
let_in both other
pcn hello other
sudo pcn-agent check

step "removal"
if [[ -n "$package" ]]; then
	sudo apt-get remove -y pcn
	[[ -e /etc/systemd/system/pcn-agent.service ]] && fail "the agent stayed"
	systemctl --user is-active --quiet pcn-hub && fail "the hub still runs"
	sudo nft list table inet pcn_isolation 2>/dev/null && fail "the firewall rules stayed"
else
	sudo pcn-agent service uninstall
	pcn-hub service uninstall
fi
step "done"
