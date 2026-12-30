# Releasing

1. Set `version` in `custom_components/pcn/manifest.json`: Home Assistant shows that number. The programs and
   the apps take theirs from the tag.
2. Tag the commit and push the tag: `git tag v1.2.3 && git push origin v1.2.3`. A tag such as `v1.2.3-rc.1`
   becomes a pre-release.
3. The workflow [release](../.github/workflows/release.yml) builds everything, installs it on Linux, macOS
   and Windows, and leaves a draft with

   | | |
   |---|---|
   | `Private-Compute-Network.dmg` | the Mac app with the programs, Apple silicon |
   | `Private-Compute-Network-Setup.exe`, `…-Setup-arm64.exe` | the Windows app with the programs |
   | `pcn_1.2.3_linux_*.deb`, `pcn_1.2.3_linux_*.tar.gz` | the programs for Linux |
   | `pcn_1.2.3_macos.tar.gz` | the programs without the app, for every Mac |
   | `checksums.txt` | SHA-256 of all of them; `install.sh` compares it |

4. Wait for the workflow [toolboxes](../.github/workflows/toolboxes.yml) and make sure that anybody can pull its
   images, see [below](#toolboxes): a job with `toolbox:` fails without them.
5. Write what is new below the table with the downloads, and publish. From then on `install.sh`, the links in [setup.md](setup.md) and HACS
   offer the new version.
6. Homebrew: `deploy/release/cask.sh 1.2.3 checksums.txt` prints the cask for the tap.
7. winget: `komac update milhero.PrivateComputeNetwork --version 1.2.3 --urls URL URL` with the addresses of
   both installers makes the pull request to `microsoft/winget-pkgs`.

The names without a version stay the same from release to release, so that links to
`releases/latest/download/…` go on working.

## Signing

Without these secrets of the repository the Mac programs are signed ad hoc, and other Macs refuse to open
them until somebody chooses *Open Anyway*, as the README and [setup.md](setup.md) say. The jobs see them for tags only.

| Secret | |
|---|---|
| `MACOS_SIGN_P12`, `MACOS_SIGN_PASSWORD` | a "Developer ID Application" certificate with its key, exported as .p12, in base64, and its password |
| `MACOS_NOTARY_KEY`, `MACOS_NOTARY_KEY_ID`, `MACOS_NOTARY_ISSUER_ID` | a key of the App Store Connect API for Apple's notary service: the .p8 file in base64, its id and the issuer's |

The Windows installer is not signed. SmartScreen warns about it until enough people have run it.

## Toolboxes

The images a job names with `toolbox:` come from `ghcr.io/milhero`. The workflow
[toolboxes](../.github/workflows/toolboxes.yml) builds and pushes them for every release, not for a pre-release, see
[images/README.md](../images/README.md). GitHub keeps the package of a new one private until somebody makes
it public in its settings.
