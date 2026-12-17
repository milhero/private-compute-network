#!/bin/sh
# Lists what pcn jobs left behind on this machine: containers, networks, volumes, job folders and
# result files. Changes nothing. Run it while no job runs (pcn devices shows the device idle); the
# agent removes leftovers at its next start anyway, this only shows whether cleanup works.
#
# Usage: check-leftovers.sh [DATA_DIR]
#   DATA_DIR defaults to /var/lib/pcn on Linux and to
#   ~/Library/Application Support/Private Compute Network/data on a Mac.
set -u

case "$(uname -s)" in
Darwin) data=${1:-"$HOME/Library/Application Support/Private Compute Network/data"} ;;
*) data=${1:-/var/lib/pcn} ;;
esac

found=0
report() {
	# report TITLE LINES: prints the lines under the title when there are any.
	if [ -n "$2" ]; then
		echo "$1:"
		echo "$2" | sed 's/^/  /'
		echo
		found=1
	fi
}

if command -v docker >/dev/null 2>&1 && docker info >/dev/null 2>&1; then
	report "Docker containers" "$(docker ps --all --filter label=pcn.managed=true --format '{{.Names}} ({{.Status}})')"
	report "Docker networks" "$(docker network ls --filter label=pcn.managed=true --format '{{.Name}}')"
	report "Docker volumes" "$(docker volume ls --filter label=pcn.managed=true --format '{{.Name}}')"
elif command -v container >/dev/null 2>&1; then
	report "Containers" "$(container list --all 2>/dev/null | awk 'NR > 1 && $1 ~ /^pcn-/ && $1 !~ /^pcn-toolbox/ {print $1}')"
	report "Networks" "$(container network list 2>/dev/null | awk 'NR > 1 && $1 ~ /^pcn-/ {print $1}')"
else
	echo "No container runtime reachable; checking files only."
fi

if [ -d "$data/jobs" ]; then
	report "Job folders and result files in $data/jobs" "$(ls -A "$data/jobs")"
else
	echo "No job folder at $data/jobs (pass the data folder as argument)."
fi

if [ "$found" = 0 ]; then
	echo "Nothing left behind."
fi
exit "$found"
