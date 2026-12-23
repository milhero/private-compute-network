#!/bin/sh
# Installs pcn on Linux and macOS, or updates it: downloads a release, compares its checksum and puts the
# programs into /usr/local/bin.
#
#   curl -fsSL https://raw.githubusercontent.com/milhero/private-compute-network/main/install.sh | sh
#
# PCN_VERSION=1.2.3 takes that version instead of the latest one, PCN_DIR=~/.local/bin another folder.
set -eu

# Everything is in a function, so that a download that breaks off runs nothing.
main() {
	repo=https://github.com/milhero/private-compute-network/releases
	url="${PCN_URL:-$repo/latest/download}"
	[ -z "${PCN_VERSION:-}" ] || url="$repo/download/v${PCN_VERSION#v}"
	dir="${PCN_DIR:-/usr/local/bin}"

	case "$(uname -s)" in
		Linux) os=linux ;;
		Darwin) os=macos ;;
		*) stop "there is no pcn for $(uname -s) here; for Windows see $repo" ;;
	esac
	case "$(uname -m)" in
		x86_64 | amd64) arch=amd64 ;;
		arm64 | aarch64) arch=arm64 ;;
		*) stop "there is no pcn for $(uname -m)" ;;
	esac
	# A program that runs under Rosetta sees an Intel Mac.
	[ "$os" != macos ] || [ "$(sysctl -n hw.optional.arm64 2>/dev/null)" != 1 ] || arch=arm64
	for p in /usr/bin/pcn /opt/homebrew/bin/pcn; do
		[ ! -e "$p" ] || stop "a package manager installed $p, so update it there"
	done

	tmp="$(mktemp -d)"
	trap 'rm -rf "$tmp"' EXIT
	curl -fsSL --proto-redir =https "$url/checksums.txt" -o "$tmp/checksums.txt" || stop "no release at $url"
	line="$(grep "  pcn_[^ /]*_${os}_$arch\.tar\.gz\$" "$tmp/checksums.txt")" || stop "this release has nothing for $os $arch"
	file="${line#*  }"
	echo "Downloading $file"
	curl -fsSL --proto-redir =https "$url/$file" -o "$tmp/$file"
	if command -v sha256sum >/dev/null; then
		sum="$(sha256sum "$tmp/$file")"
	else
		sum="$(shasum -a 256 "$tmp/$file")"
	fi
	[ "${sum%% *}" = "${line%% *}" ] || stop "$file is not what the release says it is; nothing was installed"
	mkdir "$tmp/new"
	tar -xzf "$tmp/$file" -C "$tmp/new" --strip-components=1

	sudo=""
	mkdir -p "$dir" 2>/dev/null || true
	if [ ! -w "$dir" ]; then
		command -v sudo >/dev/null || stop "$dir is not writable; run this as root or set PCN_DIR"
		echo "Writing to $dir needs sudo."
		sudo=sudo
		$sudo mkdir -p "$dir"
	fi
	for p in pcn pcn-agent pcn-hub; do
		# A running program keeps its old file this way.
		$sudo cp "$tmp/new/$p" "$dir/.$p.new"
		$sudo chmod 755 "$dir/.$p.new"
		$sudo mv -f "$dir/.$p.new" "$dir/$p"
	done
	echo "Installed pcn $("$dir/pcn" --version | sed 's/.* //') in $dir"

	# After an update the services start again with the new programs.
	updated=false
	if [ "$os" = linux ] && grep -qs "^ExecStart=$dir/" /etc/systemd/system/pcn-agent.service; then
		updated=true
		sudo "$dir/pcn-agent" service install || echo "The agent still runs the earlier version. Then: sudo pcn-agent service install" >&2
	elif [ "$os" = macos ] && grep -qs ">$dir/pcn-agent<" "$HOME/Library/LaunchAgents/pcn.agent.plist"; then
		updated=true
		"$dir/pcn-agent" service install || echo "The agent still runs the earlier version. Then: pcn-agent service install" >&2
	fi
	if grep -qs "$dir/pcn-hub" "$HOME/.config/systemd/user/pcn-hub.service" "$HOME/Library/LaunchAgents/pcn.hub.plist"; then
		updated=true
		"$dir/pcn-hub" service install || echo "The hub still runs the earlier version. Then: pcn-hub service install" >&2
	fi

	case ":$PATH:" in
		*":$dir:"*) ;;
		*) echo "Add $dir to your PATH." ;;
	esac
	$updated || echo "Next: pcn setup"
}

stop() {
	echo "install.sh: $1" >&2
	exit 1
}

main
