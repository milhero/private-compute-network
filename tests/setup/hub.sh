#!/usr/bin/env bash
# Sets up a network on a Mac or a Windows computer: the hub as a service and a second computer that joins.
# On Windows the computer runs jobs, too, in WSL; the CI's Macs have no virtualization for that. It installs
# services, so it is for throwaway machines.
#
#   CI=true tests/setup/hub.sh DIR      DIR holds pcn and pcn-hub, on Windows pcn-agent and linux/ as well
set -euo pipefail

[[ "${CI:-}" == true ]] || { echo "this changes the machine it runs on; see the first lines of $0" >&2; exit 2; }
bin="$(cd "$1" && pwd)"
export PATH="$bin:$PATH"
. "$(cd "$(dirname "$0")" && pwd)/common.sh"

restart() {
	if [[ "$(uname)" == Darwin ]]; then
		launchctl kickstart -k "gui/$(id -u)/pcn.hub"
	else
		pcn-hub service install # as after an update
	fi
}

purpose=send
if [[ "$(uname)" != Darwin ]]; then
	purpose=both
	export WSL_UTF8=1
	inside() { MSYS_NO_PATHCONV=1 wsl --distribution pcn --user root --exec "$@" < /dev/null; }
	# The hub answers on private networks only, and Windows calls a new one public.
	powershell -NoProfile -Command "Get-NetConnectionProfile | Set-NetConnectionProfile -NetworkCategory Private"
fi

step "first computer"
pcn setup --new --for "$purpose" --name box | tee "$work/box.log"
hublog="$(sed -n 's/^log: //p' "$work/box.log" | tr -d '\r')"
pcn devices

if [[ "$purpose" == both ]]; then
	grep -q "isolation: ok" "$work/box.log" || fail "the isolation is not verified"
	grep -q "the agent is running and takes jobs" "$work/box.log" || fail "the agent did not start by itself"
	grep -q "box works" "$work/box.log" || fail "the first job did not run"
	inside journalctl -u pcn-agent --no-pager | grep -E "level=(WARN|ERROR)" && fail "the agent cannot do all it should"

	step "jobs"
	mkdir "$work/project"
	# Windows, where the agent itself reaches the hub: a job must not.
	windows="$(inside ip -4 route show default | awk '{print $3}' | tr -d '\r')"
	cat > "$work/project/.pcn.yml" <<YML
version: 1
jobs:
  reach:
    image: curlimages/curl:latest
    run: |
      curl -fsS --max-time 20 -o /dev/null https://example.com
      ! curl -s --insecure --max-time 5 -o /dev/null https://$windows:7443
      sleep 15
YML
	(cd "$work/project" && git init -q && pcn run reach --wait --no-fallback --queue-timeout 2m) > "$work/reach.log" 2>&1 &
	reach=$!
	awake=""
	for _ in $(seq 40); do
		sleep 1
		awake="$(powercfg -requests)"
		[[ "$awake" == *powershell.exe* ]] && break
		kill -0 "$reach" 2>/dev/null || break
	done
	wait "$reach" || { cat "$work/reach.log"; fail "a job reaches too much or too little"; }
	[[ "$awake" == *powershell.exe* ]] || { echo "$awake"; fail "Windows may go to sleep while a job runs"; }

	step "what the desktop app sees"
	settings="$(cygpath "$LOCALAPPDATA")/Private Compute Network/config"
	field() { jq -r ".$1" "$settings/local-api.json" | tr -d '\r'; }
	jobs="$(curl -fsS -H "Authorization: Bearer $(field token)" "$(field url)/v1/jobs")"
	grep -q '"name": *"reach"' <<< "$jobs" || fail "it sees no jobs of others"

	step "after a restart of Windows"
	# What it does to WSL: the network comes back with another adapter.
	adapter() { powershell -NoProfile -Command "(Get-NetAdapter -IncludeHidden -Name 'vEthernet (WSL*').InterfaceGuid"; }
	before="$(adapter)"
	wsl --shutdown
	sleep 2
	powershell -NoProfile -Command "Get-HnsNetwork | Where-Object Name -like 'WSL*' | Remove-HnsNetwork"
	powershell -NoProfile -Command "Start-ScheduledTask -TaskName 'pcn agent'"
	pcn hello box
	after="$(adapter)"
	echo "adapter $before, then $after"
	[[ -n "$after" && "$after" != "$before" ]] || fail "the network of WSL is still the old one"

	step "the firewall"
	windows="$(inside ip -4 route show default | awk '{print $3}' | tr -d '\r')"
	reaches() { inside timeout 5 bash -c "exec 3<>/dev/tcp/$windows/7443"; }
	rule() { powershell -NoProfile -Command "$1-NetFirewallRule -Name 'pcn hub from WSL'"; }
	reaches || fail "the agent does not reach the hub"
	rule Disable
	reaches && fail "it reaches the hub without the rule, so this proves nothing"
	rule Enable
	pcn-agent check

	step "update"
	pcn-agent service install
	pcn hello box
fi

step "second computer"
address=()
if [[ "$(uname)" == Darwin ]]; then
	# macOS keeps the local network from both programs until somebody clicks on Allow; see the last step.
	grep -q "Local Network" "$work/box.log" || fail "it does not say what to allow"
	address=(--hub https://127.0.0.1:7443)
fi
let_in send laptop "$work/laptop" ${address[@]+"${address[@]}"}
PCN_HOME="$work/laptop" pcn devices

step "after a restart of the hub"
restart
for _ in $(seq 30); do pcn devices && break; sleep 1; done
sleep 3
pcn devices || fail "the hub does not come back"
starts="$(grep -c "pcn-hub listening" "$hublog")"
[[ "$starts" == 2 ]] || fail "the hub started $starts times, not twice"

if [[ "$purpose" == both ]]; then
	step "removal of the agent"
	pcn-agent service uninstall
	powershell -NoProfile -Command "if (Get-ScheduledTask -TaskName 'pcn agent' -ErrorAction SilentlyContinue) { exit 1 }" || fail "the task stayed"

	step "a computer that runs jobs and sends them joins"
	# This one once more, as if it were another: without identities, but the first may still invite.
	mkdir -p "$work/first/config"
	mv "$settings"/client.* "$settings/ca.crt" "$work/first/config/"
	inside rm -rf /etc/pcn /var/lib/pcn
	first="$work/first"
	let_in both other
	pcn hello other
	pcn-agent service uninstall
	wsl --unregister pcn
	mv "$work/first/config"/* "$settings/"
	first=""
fi

step "removal"
pcn remove laptop
PCN_HOME="$work/laptop" pcn devices && fail "the removed computer still gets answers"
pcn-hub service uninstall
pcn devices && fail "the hub still runs"
pcn-hub service uninstall && fail "it was removed twice"

if [[ "$(uname)" == Darwin ]]; then
	step "finding the hub, as root, which macOS allows"
	sudo "$bin/pcn-hub" --config "$HOME/Library/Application Support/Private Compute Network/config/hub/hub.yml" serve --log "$work/root.log" &
	sleep 3
	sudo env PCN_HOME="$work/root" "$bin/pcn" setup AAAA-AAAA-AAAA-AAAA --name x 2>&1 | tee "$work/found" || true
	sudo killall pcn-hub
	grep -q "the hub does not know this code" "$work/found" || fail "the hub was not found"
fi
step "done"
