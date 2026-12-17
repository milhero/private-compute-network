#!/usr/bin/env bash
# Builds a toolbox image for the architecture of the local container engine and writes the
# compressed archive that `pcn toolbox publish` uploads to the hub.
#
#   images/build.sh base                 version defaults to today's date, e.g. 2026.12.17
#   images/build.sh node 2026.12.17      node builds on base with the same version (BASE_VERSION)
#   images/build.sh base --local         tag as :local only, for `pcn run --local` on this machine
#
# Environment: DOCKER (engine command, default docker), BASE_VERSION, OUT (archive directory).
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
docker="${DOCKER:-docker}"

name="${1:-}"
[[ -n "$name" && -f "$here/$name/Dockerfile" ]] || {
	echo "usage: $0 <toolbox> [version|--local]" >&2
	echo "toolboxes: $(cd "$here" && ls -d */ | tr -d / | tr '\n' ' ')" >&2
	exit 2
}
version="${2:-$(date -u +%Y.%m.%d)}"
local_only=false
if [[ "$version" == --local ]]; then
	version=local
	local_only=true
fi
[[ "$version" =~ ^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$ ]] || { echo "bad version: $version" >&2; exit 2; }

case "$("$docker" version --format '{{.Server.Arch}}')" in
	amd64 | x86_64) arch=amd64 ;;
	arm64 | aarch64) arch=arm64 ;;
	*) echo "unsupported engine architecture" >&2; exit 1 ;;
esac

tag="pcn-toolbox/$name:$version"
args=()
if [[ "$name" != base ]]; then
	args+=(--build-arg "BASE=pcn-toolbox/base:${BASE_VERSION:-$version}")
fi

echo "building $tag for $arch"
"$docker" build --pull=false "${args[@]}" \
	--label "pcn.toolbox=$name" --label "pcn.version=$version" \
	-t "$tag" "$here/$name"

if $local_only; then
	echo "tagged $tag"
	exit 0
fi

out="${OUT:-$here/dist}"
mkdir -p "$out"
file="$out/$name-$version-$arch.tar.zst"
"$docker" save "$tag" | zstd -q -T0 -12 -f -o "$file"
echo "wrote $file ($(du -h "$file" | cut -f1))"
echo "publish with: pcn toolbox publish $name $version $arch $file"
