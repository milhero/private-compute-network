#!/usr/bin/env bash
# Tries out what a toolbox is for, as a job would: without root and without rights.
#
#   images/test.sh node        tests pcn-toolbox/node:local, see build.sh
set -euo pipefail

name="${1:-}"
playwright="$(sed -n 's/^ARG PLAYWRIGHT_VERSION=//p' "$(dirname "$0")/browser/Dockerfile")"
version='{"packageManager":"pnpm@9.0.0"}'
case "$name" in
	base) try='echo "int main(){return 0;}" > a.c && gcc a.c -o a && ./a && git init -q r && curl --version && jq --version && sqlite3 --version' ;;
	node) try="node --version && echo '$version' > package.json && pnpm --version | grep '^9'" ;;
	python) try='python3 -m venv v && v/bin/pip --version && uv --version' ;;
	java) try='echo "class A { public static void main(String[] a) { System.out.println(\"runs\"); } }" > A.java && java A.java && mvn --version' ;;
	browser) try="npx -y playwright@$playwright screenshot 'data:text/html,<h1>hello' page.png && test -s page.png" ;;
	video) try='ffmpeg -loglevel error -f lavfi -i testsrc=duration=1 -c:v "$(pcn-encoder)" test.mp4 && ffprobe -loglevel error -show_entries stream=codec_name test.mp4 | grep h264' ;;
	*) echo "usage: $0 base|node|python|java|browser|video" >&2; exit 2 ;;
esac
exec ${ENGINE:-docker} run --rm --user 12345:12345 --cap-drop ALL --security-opt no-new-privileges --memory 2g \
	--env HOME=/tmp --workdir /tmp "pcn-toolbox/$name:local" bash -euo pipefail -c "$try"
