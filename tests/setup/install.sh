#!/usr/bin/env bash
# Runs install.sh against the archives in DIR the way somebody does who has nothing yet.
#
#   CI=true tests/setup/install.sh DIR      DIR holds checksums.txt and the archives
set -euo pipefail

[[ "${CI:-}" == true ]] || { echo "this installs programs on the machine it runs on" >&2; exit 2; }
release="$(cd "$1" && pwd)"
root="$(cd "$(dirname "$0")/../.." && pwd)"
. "$root/tests/setup/common.sh"

step "a changed archive"
cp -R "$release" "$work/changed"
for f in "$work/changed"/pcn_*.tar.gz; do echo x >> "$f"; done
PCN_URL="file://$work/changed" sh "$root/install.sh" && fail "it installs a changed archive"
[[ -e /usr/local/bin/pcn ]] && fail "a changed archive left something"

step "installation"
PCN_URL="file://$release" sh "$root/install.sh" | tee "$work/log"
grep -q "Next: pcn setup" "$work/log" || fail "it does not say how to go on"
for p in pcn pcn-agent pcn-hub; do "/usr/local/bin/$p" --version; done

step "update"
PCN_URL="file://$release" sh "$root/install.sh"
sudo rm /usr/local/bin/pcn /usr/local/bin/pcn-agent /usr/local/bin/pcn-hub
step "done"
