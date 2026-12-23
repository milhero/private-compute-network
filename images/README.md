# Toolboxes

A toolbox is a container image made for jobs. Every release publishes the toolboxes below as
`ghcr.io/milhero/pcn-toolbox-<name>` for amd64 and arm64, and a device takes them from there when
its network has none of its own. A job that needs no toolbox can name any public image instead
([project-file.md](../docs/project-file.md#public-images)).

A network can also build its own, for example with more programs in them, and publish them to its hub:
an agent then loads the version the hub names the first time a job needs it.

| Toolbox | Contents |
|---|---|
| `base` | Debian, bash, git, curl, build-essential, python3, jq, zstd, MariaDB and SQLite clients, and what deploy scripts often call: acl, age, rsync, ssh, gnupg, file |
| `node` | `base` plus the newest Node.js 22 and pnpm 9, 10 and 11: `pnpm` runs the major version in the project's `packageManager` field, else pnpm 10 (pnpm 11 when `pnpm-workspace.yaml` uses `allowBuilds`) |
| `python` | `base` plus Python 3 (Debian, currently 3.13) with venv, pip and headers, and uv for other Python versions |
| `java` | `base` plus OpenJDK 21 and Maven; Gradle projects use their wrapper |
| `browser` | `node` plus Chromium for Playwright 1.64.1 and its system libraries |
| `video` | `browser` plus ffmpeg (with NVENC on amd64) and `pcn-encoder` |

Build on a machine whose container engine has the target architecture, then publish:

```sh
images/build.sh base 2026.12.17
images/build.sh node 2026.12.17          # builds on base 2026.12.17
images/build.sh browser 2026.12.17       # builds on node 2026.12.17, video on browser
pcn toolbox publish node 2026.12.17 amd64 images/dist/node-2026.12.17-amd64.tar.zst
```

On a Mac, `ENGINE=container images/build.sh base` builds the arm64 toolbox with Apple container.

`images/build.sh node --local` only tags `pcn-toolbox/node:local`, which `pcn run --local` prefers on
this machine. `images/test.sh node` tries that one out.

Versions are dates (`YYYY.MM.DD`, a further `.N` for a second build on the same day). Node.js is taken
from nodejs.org and checked against its published SHA-256 list.
