#!/usr/bin/env bash
# Prints the Homebrew cask of a release: the Mac app with the three programs as commands.
#
#   cask.sh 1.2.3 checksums.txt > homebrew-tap/Casks/private-compute-network.rb
set -euo pipefail

version="${1#v}"
sha="$(awk '$2 == "Private-Compute-Network.dmg" { print $1 }' "$2")"
[[ "$sha" =~ ^[0-9a-f]{64}$ ]] || { echo "$2 has no Private-Compute-Network.dmg" >&2; exit 1; }

cat <<CASK
cask "private-compute-network" do
  version "$version"
  sha256 "$sha"

  url "https://github.com/milhero/private-compute-network/releases/download/v#{version}/Private-Compute-Network.dmg"
  name "Private Compute Network"
  desc "Runs tests, builds and renders on your own computers"
  homepage "https://github.com/milhero/private-compute-network"

  depends_on arch: :arm64
  depends_on macos: :tahoe

  app "Private Compute Network.app"
  binary "#{appdir}/Private Compute Network.app/Contents/Helpers/pcn"
  binary "#{appdir}/Private Compute Network.app/Contents/Helpers/pcn-agent"
  binary "#{appdir}/Private Compute Network.app/Contents/Helpers/pcn-hub"

  generate_completions_from_executable "#{appdir}/Private Compute Network.app/Contents/Helpers/pcn", "completion"

  # launchd starts the services again, with the new programs.
  postflight do
    ["pcn.hub", "pcn.agent"].each do |service|
      system_command "/bin/launchctl", args: ["kill", "SIGTERM", "gui/#{Process.uid}/#{service}"], must_succeed: false
    end
  end

  # Not the services: Homebrew runs this for every update, too.
  uninstall quit: "de.milanronnenberg.pcn"

  zap launchctl: ["pcn.agent", "pcn.hub"],
      trash:     [
        "~/Library/Application Support/Private Compute Network",
        "~/Library/LaunchAgents/pcn.agent.plist",
        "~/Library/LaunchAgents/pcn.hub.plist",
        "~/Library/Preferences/de.milanronnenberg.pcn.plist",
      ]
end
CASK
