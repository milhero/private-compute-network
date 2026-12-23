# Configuration

Every value has a default; a file only needs what differs. Sizes are written as `512M`, `20G`,
durations as `90s`, `15m`, `6h`. Restart the service after a change (`systemctl restart pcn-agent`,
`systemctl restart pcn-hub`; on a Mac the agent restarts from the menu bar app).

## agent.yml

Linux and WSL2: `/etc/pcn/agent.yml`. Mac: `~/Library/Application Support/Private Compute Network/config/agent.yml`.
`pcn-agent join` writes `hub`, `name` and `tags`.

| Key | Default | Meaning |
|---|---|---|
| `hub` | from enrollment | hub address |
| `name` | from enrollment | device name |
| `tags` | none | free labels, e.g. `vps`; tags fixed by the hub at enrollment cannot be dropped |
| `limits.max_jobs` | 0 | jobs at the same time; `0` is automatic: as many as there is room for, see [jobs side by side](architecture.md#jobs-side-by-side) |
| `limits.cpus` | half the cores, at least 2 | CPUs all jobs together may use |
| `limits.memory` | half the memory | memory all jobs together may use; `pcn-agent join` writes the value for this machine into a new `agent.yml`, `4G` where the line is missing |
| `limits.gpu` | false | the device offers its GPU; video jobs then use it |
| `cache_limit` | `20G` | size of the dependency caches; the oldest are removed beyond it |
| `min_disk_free` | `5G` | below this much free space the device trims its cache, deletes the images it fetched and then takes no new jobs; below half of it, running jobs are stopped; `0` turns the check off |
| `data_dir` | `/var/lib/pcn`, on a Mac next to the config | job folders and caches |
| `runtime` | `docker`, on a Mac `apple` | container engine |
| `network_pool` | `10.213.0.0/16` | addresses for job networks; the isolation firewall uses the same range |
| `network_pool_v6` | `fd00:7063:6e00::/48` | IPv6 range for job networks on a Mac |
| `dns` | the device's own | resolvers inside jobs; `pcn-agent join` sets public ones when jobs cannot reach the device's own, for example a router |
| `registries` | six public ones | hosts that images of jobs and services may come from, see [project-file.md](project-file.md#public-images) |
| `probe_image`, `probe_targets` | busybox, none | the isolation check: a probe container must fail to reach the hub and each target |
| `local_api` | `127.0.0.1:7444` | address for the desktop apps; `off` turns it off |
| `heartbeat` | `10s` | how often the device reports to the hub |
| `probes` | false | let the hub ask this device to check open ports from outside ([surface.md](surface.md)); only for the server |
| `presence.gpu_percent` | 40, on a Mac 70 | no new jobs while the GPU is busier than this, pcn's own GPU jobs not counted; `0` off |
| `presence.processes` | none | no new jobs while one of these programs runs, e.g. `blender.exe` |
| `presence.fullscreen` | true | no new jobs while a full-screen program is in front (reported by the desktop app) |
| `presence.throttle_cpus` | 2 | CPUs a running job keeps while the machine is in use; `0` leaves it alone |
| `presence.calm` | `2m` | how long the machine must be quiet again before it takes jobs |
| `presence.shutdown` | on WSL2 Windows' `shutdown.exe /s /t 30`, elsewhere none | command that switches the machine off when the hub asks; empty refuses ([power.md](power.md)) |
| `presence.while_active` | `full` | what jobs do while someone works at the machine: `full` runs them as usual, `gentle` throttles running jobs to `presence.throttle_cpus` (or a quarter of `limits.cpus` when that is `0`) at low priority, `away` starts no new jobs and lets running ones finish. A container engine that cannot throttle (Apple's) treats `gentle` as `away` |
| `presence.battery` | false | take jobs on battery, too; otherwise a laptop then takes only those sent to it by name (`pcn run --device`) |
| `presence.active_idle` | `2m` | someone works at the machine while the desktop app reports input more recent than this; without the app, while someone is signed in |

### agent.local.yml

Next to `agent.yml`. The agent writes it when the desktop app changes a setting and reads it after
`agent.yml`, so its values win; `agent.yml` stays as you wrote it. It holds only
`presence.while_active` (as `while_active`), `limits.cpus`, `limits.memory`, `limits.gpu` and
`cache_limit`; any other key in it is ignored with a warning. Delete the file to go back to
`agent.yml` alone.

## hub.yml

`/etc/pcn/hub.yml` for a hub set up with `install-hub.sh`, otherwise in the folder `pcn-hub init` names.

| Key | Default | Meaning |
|---|---|---|
| `listen` | `:7443` | API address |
| `data_dir` | from `pcn-hub init` | database and stored files |
| `hosts` | none | fixed names and addresses in the hub's certificate; the certificate is renewed when they change |
| `discovery` | false | devices on the local network find the hub by the name `pcn-<id>.local`; `pcn-hub init` turns it on when it gets no `--hosts` |
| `blob_quota` | `40G` | space for snapshots, toolboxes and results |
| `min_disk_free` | `2G` | uploads are refused when they would leave less free space on the hub's disk; `pcn run --wait` then runs the job locally |
| `snapshot_retention` | `1h` | how long project snapshots stay after their jobs ended |
| `result_retention` | `168h` | how long job results stay |
| `log_retention` | `720h` | how long job logs stay |
| `surface` | no targets | the attack surface report, see [surface.md](surface.md) |
| `busy_percent` | 85 | a device gets no new jobs while other programs keep its processor busier than this for half a minute; it does again a minute after the load fell 15 points below. Jobs that can run nowhere else (`vps-only` or pinned) go there all the same, others after ten minutes of waiting. `0` off |
| `stats.baseline_tag` | `vps` | devices with this tag are what the statistics count saved time against ([api.md](api.md#statistics)) |
