#!/usr/bin/env bash
# Sets up a network on a Mac or a Windows computer that runs no jobs: the hub as a service and a second
# computer that joins. The runners of the CI have no virtualization, so jobs run in linux.sh only. It
# installs services, so it is for throwaway machines.
#
#   CI=true tests/setup/hub.sh DIR      DIR holds pcn and pcn-hub
set -euo pipefail

[[ "${CI:-}" == true ]] || { echo "this changes the machine it runs on; see the first lines of $0" >&2; exit 2; }
bin="$(cd "$1" && pwd)"
export PATH="$bin:$PATH"
. "$(cd "$(dirname "$0")" && pwd)/common.sh"

restart() {
	if [[ "$(uname)" == Darwin ]]; then
		launchctl kickstart -k "gui/$(id -u)/pcn.hub"
	else
		powershell -NoProfile -Command "Stop-ScheduledTask -TaskName 'pcn hub'; Start-ScheduledTask -TaskName 'pcn hub'"
	fi
}

if [[ "$(uname)" != Darwin ]]; then
	# The hub answers on private networks only, and Windows calls a new one public.
	powershell -NoProfile -Command "Get-NetConnectionProfile | Set-NetConnectionProfile -NetworkCategory Private"
fi

step "first computer"
pcn setup --new --for send --name box | tee "$work/box.log"
hublog="$(sed -n 's/^log: //p' "$work/box.log" | tr -d '\r')"
pcn devices

step "second computer"
let_in send laptop "$work/laptop"
PCN_HOME="$work/laptop" pcn devices

step "after a restart of the hub"
restart
for _ in $(seq 30); do pcn devices && break; sleep 1; done
pcn devices || fail "the hub does not come back"

step "removal"
pcn remove laptop
PCN_HOME="$work/laptop" pcn devices && fail "the removed computer still gets answers"
pcn-hub service uninstall
pcn devices && fail "the hub still runs"
pcn-hub service uninstall && fail "it was removed twice"
step "done"
