# The project file `.pcn.yml`

A project declares its jobs in `.pcn.yml` at the root of its git repository. `pcn run <job>` packs the
working tree (tracked files plus uncommitted changes, never ignored files), sends it to the hub and
runs the job in a fresh container on the device that will finish first.

`pcn init` writes the file. It recognizes Node.js (npm, pnpm, yarn, bun), Python (pip, uv, Poetry),
Go, Rust, Java (Maven, Gradle) and .NET, in the root and in the folders right below it, and adds a job for
the tests and one for the build. `pcn init --print` only shows what it would write. Then try the job on
this machine with `pcn run test --local`, or on the network with `pcn run test`.

Editors with a YAML language server complete and check the keys: the first line that `pcn init` writes
points them to [schema/pcn.schema.json](../schema/pcn.schema.json).

```yaml
version: 1
project: web-shop            # lowercase name; defaults to the folder name
jobs:
  test-without-db:
    kind: test               # test | build | video                         [test]
    toolbox: node            # base, node, python, java, browser, video or your own, see images/ [base]
    # image: node:22         # or a public image instead of a toolbox, see below
    run: |                   # bash -eo pipefail, started in the project root
      pnpm install --frozen-lockfile
      pnpm -r test
    timeout: 30m             # hard limit, at most 24h                       [30m]
    shards: 4                # split into parts that run side by side, see below
    # reuse: 7d              # take an earlier result for the same files, see below  [off]
    resources:
      cpus: 4                # as many as it can use; fewer do as well      [2]
      memory: 8G             # K, M, G, T        [4G, or less if no device has that]
      gpu: false
    network: internet        # internet | none                              [internet]
    locality: anywhere       # anywhere | home (no vps or away) | vps-only  [anywhere]
    arch: [amd64]            # only on devices with this processor, see below  [amd64 and arm64]
    cache: [pnpm]            # npm, pnpm, yarn, bun, pip, uv, go, cargo, maven, gradle, nuget, playwright
    time_zone: Europe/Berlin # local time in the job               [the zone of the machine running pcn run]
    env:
      NODE_OPTIONS: --max-old-space-size=4096
    secrets: [NPM_TOKEN]     # stored with `pcn secret set <project> <name>`
    services:
      db:                    # reachable from the job as host "db"
        image: mariadb:11.8
        env: {MARIADB_ROOT_PASSWORD: test}
        tmpfs: [/var/lib/mysql]
        memory: 2G
        ready: healthcheck.sh --connect
        ready_timeout: 2m
    outputs:
      reports: [reports]     # always brought back, also after a failure
      artifacts: [dist]      # brought back too
    replaces:                # commands this job stands for, see below
      - pnpm -r test
```

Unknown keys are rejected, so a typo fails loudly instead of being ignored.

## What a job sees

- `/work`: the project as it was packed: what git tracks and new files it does not ignore. Submodules and
  other repositories inside the project stay out, and `pcn run` names them. Writes stay inside the job.
- `/cache/<kind>`: the dependency cache of this project on this device, shared between runs. The
  usual variables point at it (`npm_config_store_dir`, `PIP_CACHE_DIR`, `GOMODCACHE`, ...).
- `/run/secrets/<NAME>`: each secret as a file. Single-line secrets are also in the environment as
  `NAME`; multi-line ones as `NAME_FILE`, the path of the file. Secret values are blanked out of the log.
- `/tmp`: an empty, private folder on the device's disk, removed with the job. `HOME` is
  `/tmp/home`.
- `TZ`: the job's `time_zone`. Without one in the file, `pcn run` sends the zone of the machine it
  runs on, so dates and times print as they do in a run there; where that zone cannot be read
  (Windows), the job runs in UTC. `TZ` in `env` wins over both.
- On Linux devices the job runs as an unprivileged user named `job`, with the agent's uid;
  `/etc/passwd` and `/etc/group` hold `job` and the system accounts of a Debian image (`root`,
  `daemon`, `www-data`, `nobody`, ...), so scripts can name them. On a Mac every job has a small Linux
  virtual machine of its own and is the user root in there, so a script must not depend on who it runs as.
- `CI=true`, `PCN=1`, `PCN_JOB_ID`, `PCN_PROJECT`, `PCN_JOB`, `PCN_ATTEMPT` (1, or more when
  the job starts again because its device was lost); for a job split into parts also `PCN_SHARD` (1 to N) and `PCN_SHARDS` (N).
- `PCN_CPUS`: the whole cores the job may use. Programs that count the cores themselves see those of
  the device and start too many workers; `vitest run --maxWorkers=$PCN_CPUS` starts as many as fit.

The job has no capabilities, on a Mac not even as root, and cannot reach the device, the home
network, private address ranges or other jobs. With `network: none` it cannot reach anything. Helper
services share the job's private network and nothing else. The job reaches each by its name; on a Mac the
services do not know each other's names, only the job does. They may start as root, as database images
do, but keep only the capabilities needed to set up their data directory and switch users (CHOWN,
SETUID, SETGID, DAC_OVERRIDE, FOWNER), get one CPU unless `cpus` says otherwise, and their `tmpfs`
paths are mounted without exec, setuid or device files.

## Public images

A job that needs no toolbox names an image instead, and services always do:

```yaml
jobs:
  test:
    image: node:22
    run: |
      npm ci
      npm test
    cache: [npm]
```

Each device pulls the image itself. `run` starts with bash where the image has it and with `sh -e`
otherwise. The job runs as the same user as in a toolbox and without capabilities, so do not count on
`apt-get install` in it: choose an image that has what the job needs. `pip install` puts its programs into
`~/.local/bin`, which is on the `PATH`.

Images come from public registries only: by default Docker Hub, ghcr.io, quay.io, mcr.microsoft.com,
public.ecr.aws and registry.gitlab.com (`registries` in agent.yml changes the list). A device looks
once a day whether a tag it pulled has moved on, keeps what it has when the registry does not answer,
and deletes an image 30 days after its last job. To get the same image everywhere and forever, name its
digest: `node:22@sha256:...`. The signed result says which digest a job ran in.

Before a device uses an image it asks the registry for it without a login. An image that only your own
login can pull, or that somebody built on the device, is refused: a job could otherwise read the files
of another project in it. Images that were on the device before pcn are never replaced or deleted.

A device whose agent is older than this key gets no such job; the reason reads "pcn-agent needs an
update".

## Commands a job stands for

`replaces` lists the commands that do on this machine what the job does on the network. A coding agent
that starts one of them is pointed to the job instead ([integrations.md](integrations.md)). List a
command only when the job tests or builds exactly the same: a job for the whole project must not
stand for the suite of one package.

Each line is one plain command as typed at the project root, with a `cd` in front if it runs in a
folder. `npx x` and `pnpm exec x`, `npm run test` and `npm test` count as the same, and so do options
that only change the output or the number of workers (`--reporter=`, `--maxWorkers=`). A file name, a
filter or any other option makes it another command. `replaces` stays on the machine that reads it; the
hub never sees it. Versions of `pcn` before it reject the key, so update `pcn` first where the
project is used.

## Browsers and video

The `browser` toolbox has Chromium for the Playwright version named in `images/README.md`. A project
on another Playwright version adds `playwright` to `cache` and runs `pnpm exec playwright install
chromium` first; the browser is then downloaded once per device and kept.

Jobs of `kind: video` get the device's NVIDIA GPU where the agent allows GPU jobs, without needing
one: the hub may still place them on a machine without. In the `video` toolbox,
`ffmpeg -c:v "$(pcn-encoder)"` encodes with NVENC on the PC and with libx264 elsewhere.

```yaml
jobs:
  film:
    kind: video
    toolbox: video
    run: |
      pnpm install --frozen-lockfile
      pnpm exec playwright test record.spec.ts
      ffmpeg -y -i out/raw.webm -c:v "$(pcn-encoder)" -b:v 8M out/film.mp4
    resources: {cpus: 6, memory: 8G}
    cache: [pnpm]
    outputs:
      artifacts: [out/film.mp4]
```

## Building for another computer

A Mac runs jobs on arm64, most PCs and servers on amd64. Tests rarely care, but a program, a container image or
`node_modules` with native parts only starts on the kind of processor it was built on. `arch` keeps a job on
the devices that have it:

```yaml
jobs:
  build:
    toolbox: node
    run: |
      npm ci
      npm run build
    arch: [amd64]            # the server this goes to
    outputs:
      artifacts: [dist]
```

Without a device of that kind the job waits, and `pcn run` says so. The key `target_arch` is accepted and has no
effect.

## Splitting a job into parts

With `shards: N` a job runs as N jobs at the same time, each with its own container, helper services
and cache, on one device or several: the hub places every part where it finishes first. The command
decides what a part does from `PCN_SHARD` and `PCN_SHARDS`, for example
`vitest run --shard=$PCN_SHARD/$PCN_SHARDS`. Outputs of all parts are written back into the same
project, so a part should name its files after its number (`reports/junit-$PCN_SHARD.xml`).

`pcn run` streams the logs of all parts with `[2/4]` in front of every line, and exits with 0 when
every part succeeded, otherwise with the code of the first part that did not. `--shards N` overrides
the number (`--shards 1` runs the job whole), `--shard 2` repeats only that part, and `--failed`
repeats every part whose last run did not succeed. `--failed` ends by saying which of the other parts
passed with the same files and which passed before the last changes; only a run of all parts says that
the last ones still pass. The forecast learns from runs split the same way; `pcn estimate` shows the
time of one part.

## Files that already passed

`pcn run` says when the same job already passed with the same files, and runs it all the same. The
same files means every file of the snapshot by name, content and executable bit; the commit and the times
of the files do not count.

A job with `reuse` skips such a run and takes the earlier result, outputs included:

```yaml
jobs:
  build:
    image: node:22
    run: make
    network: none
    reuse: 7d
    outputs:
      artifacts: [dist]
```

It is off unless a job asks for it, because the result of a job may depend on more than its files. The
hub reuses a result only when all of this holds, and runs the job otherwise:

- The earlier run succeeded on a device of the network, at most this long ago (30 days at most), and its
  outputs are still there (the hub keeps them for `result_retention`, a week by default).
- The files are the same. The hub works that out from the snapshots itself.
- The job is the same: command, environment, resources, services, time zone and all other keys.
- The toolbox and every image are still the ones the earlier run had. For public images the hub asks the
  registry; a registry that does not answer means the job runs.
- The device that would get the job now has the same architecture.
- The device that ran it is still in the network and has not joined again since.
- Whoever submits the job may see the earlier one in full: a device with the role `submit` gets only
  results of its own jobs, one with the role `client` those of all.
- The job has `network: none` and no secrets, because what comes from there can change unnoticed.

Two things are not compared: the times of the files, and what the dependency cache of a device held.
Outputs that git does not ignore are part of the next snapshot and make it another one; `pcn run` points
that out.

`pcn run <job> --fresh` runs the job in any case, and so does `--device`. A reused result shows up in the
job list as a job of its own that names the one it comes from. The hub signs it again, and
`pcn verify` accepts it ([signing.md](signing.md)).

## Results and exit codes

`pcn run <job> --wait` streams the log, writes the declared outputs back into the project (only those
paths, never symlinks, and only with a valid signature of the hub; artifacts of a successful job
replace the old ones as a whole, see [signing.md](signing.md)) and exits with:

| Code | Meaning |
|---|---|
| the job's own | the job ran and ended with that code (0 = success) |
| 124 | the job ran into its timeout |
| 125 | pcn itself failed: hub unreachable with `--no-fallback`, job lost, invalid project file, ... |
| 130 | cancelled (Ctrl-C cancels the job on the network as well) |

Scripts that have their own fallback use `pcn run <job> --wait --no-fallback` and treat 125 as
"run it the old way". `--offload` goes one step further for scripts on the server: the job may only run
on another device, and pcn exits with 125 right away when none can take it, or after `--queue-timeout`
(default 2 minutes, plus twice the boot time when the hub may have to wake a device) when none started
it. A sleeping device counts only with automatic waking on, and only when starting it pays off by the
hub's rule ([integrations.md](integrations.md)): once earlier runs show how long the job takes on the
server, a short one exits with 125 right away instead of waking anything. Without `--no-fallback`, `--wait` runs the job on this machine when the hub
cannot be reached and reports it to the hub later.

`--json` prints the finished job as JSON on stdout; the log then goes to stderr.

`--attach NAME=PATH` sends a file from outside the project along with the snapshot; the job finds it
at `.pcn/attach/NAME`. Deploy scripts use it for inputs they prepare on the spot, such as a schema
dump of a test database, that do not belong in the repository.
