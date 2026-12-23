# Architecture

Private Compute Network (pcn) turns a handful of owned machines into one private compute pool. Test suites, builds and video renders are queued centrally and run on whichever device will finish them first, each in a fresh, isolated container. Results go back to the submitter; nothing accumulates on the devices.

## Components

| Component | Runs on | Responsibility |
|---|---|---|
| `pcn-hub` | one of the computers, or a small always-on Linux host (container or VM) | registry, queue, scheduling, forecasts, blob store, certificate authority, API, audit log, wake-on-LAN |
| `pcn-agent` | every compute device (Linux, WSL2, macOS) | reports state, leases jobs, runs them in fresh containers, uploads logs and results, always cleans up, manages toolboxes and cache |
| `pcn` | everywhere | CLI, terminal UI (`pcn top`), pages in the browser (`pcn ui`), MCP server (`pcn mcp`), local fallback |
| macOS app | macOS | window with overview, jobs, history, projects; settings window; menu bar status and control |
| Windows app | Windows | window with overview, jobs, history, projects and settings; tray status and control |
| Home Assistant integration | Home Assistant | devices, sensors, buttons, events |

The hub never runs jobs itself.

## Network

```
                Internet
  server ─────────────────────────── laptop (remote, existing home VPN)
  pcn-agent (capped), pcn                pcn-agent, Mac app, pcn
       │  WireGuard tunnel opened              │
       │  from home to the server              │
  ─────┼──────────────── home network ─────────┼─────────
       │                                       │
  pcn-hub ◄────────────────────────────────────┘
     ▲  ▲
     │  └── Home Assistant
     └───── desktop PC: pcn-agent (service), tray app, woken by the hub
```

- The hub dials a dedicated WireGuard tunnel to the server. Through it the server reaches only the hub API port; nothing is routed into the home network. No port is opened at home.
- All API traffic uses mutual TLS. The hub runs its own small CA; devices join with a one-time, short-lived code and receive a certificate that carries their roles. A person lets each one in by typing the number it shows, which is made from its key ([setup.md](setup.md#adding-devices)). Certificates renew automatically and can be revoked.

## Jobs side by side

With `limits.max_jobs: 0` a device takes as many jobs as it has room for. The hub decides that each
time, from what the device reports every ten seconds. The first job needs only to fit the limits;
another one starts beside it while

- the cores the jobs ask for stay within the device's CPU limit (10 % more at most),
- the processor is less than 85 % busy,
- the memory the jobs will likely use stays within the memory limit, and
- that memory is free right now, with 2 GB left over. For a PC with the agent in WSL the free memory
  of Windows counts too, which the desktop app reports, so a browser with many tabs or a game's
  launcher keeps its memory.

What a job will likely use is the highest memory its last runs were seen using plus 30 %, once three
runs were measured; until then it is what the job asks for. A job still may use all it asks for.
A number above 0 in `limits.max_jobs` is a fixed limit, and the hub then plans with what the jobs
ask for.

### Beside another job, or elsewhere?

Jobs beside each other share cores, caches and memory bus, so each takes longer than alone. The hub
learns for every device how much: it looks at the last 400 runs, works out which ran at the same time
and how many cores the others asked for, and finds the factor that best explains why the same job
took different times. Until a device has such runs the hub assumes that a fully used device makes
a job take 1.8 times as long.

With that it compares, for each device, when the new job would be done, and adds how much later the
jobs already running there would be done because of it. So a second job goes to the PC when the PC is
still quickest with two, to another device when that one gets both done sooner, and waits for the PC
when running together would take longer than one after the other. `pcn estimate` and the job details
show the numbers. What a job asks for is often more than it uses: once three of its runs were
measured, the hub plans with the cores and memory they really used. Past run times count as if each run had been alone, so a crowded evening does not
make a device look slow.

### What devices measure

Every ten seconds a device sends all it can read: processor load, busiest core, clock, temperature,
time lost to other virtual machines, how much of the time work waited for processor, memory or disk,
swap, disk and network traffic, and load, memory, temperature, power and clock of an NVIDIA card. A
value a device cannot read is missing, never zero. Inside WSL and on a rented server the processor's
temperature is not visible, and macOS gives it only to programs of the administrator; there the
limit macOS puts on the processor's speed stands in for it.

The hub keeps minutes for 14 days and hours for two years, and for each job what it used and the
state its device was in. `pcn sensors <device>` shows them, `pcn job` what one job used.

Storing a value does not make it count. The hub compares the state a job found when it was assigned
with how much longer or shorter than usual the job then took. A value counts only when the two go
together so clearly that chance would do the same in less than one of a hundred tries over all values
together. That takes at least 12 measured runs on a device. Then the value stretches or shrinks that
device's forecasts by what was learned, never beyond 0.75 to 1.6 times, and at most three values
count at once. A run that failed sooner than any successful one took is left out of the forecasts.

## Jobs

A job is a toolbox image, a command, inputs and declared outputs. Projects describe their jobs in `.pcn.yml`:

```yaml
version: 1
project: example
jobs:
  api-tests:
    kind: test            # test | build | video
    toolbox: node         # base | node | java | python | browser | video
    run: pnpm install --frozen-lockfile && pnpm test
    timeout: 30m
    resources: {cpus: 4, memory: 6G}
    services:
      db:
        image: mariadb:10.11
        env: {MARIADB_ROOT_PASSWORD: test}
        tmpfs: [/var/lib/mysql]
        ready: mariadb-admin ping -uroot -ptest
    outputs:
      reports: [junit.xml]
      artifacts: [coverage]
    secrets: [NPM_TOKEN]
    locality: anywhere    # anywhere | home | vps-only
    network: internet     # internet | none
    cache: [pnpm]
```

Lifecycle:

1. **Submit**: `pcn run <job>` packs the working tree (tracked files plus uncommitted changes, without ignored files) and sends it to the hub.
2. **Schedule**: the hub picks the device with the shortest expected completion time among eligible ones.
3. **Transfer**: the agent fetches snapshot and toolbox.
4. **Run**: fresh container, helper services next to it on a private per-job network, logs streamed live.
5. **Collect**: declared outputs go back to the hub and from there to the submitter.
6. **Clean up**: container, network, services and job folder are removed, always. A sweep at agent start removes leftovers after a crash or power loss.
7. **Learn**: duration, device and conditions feed the forecast.

## Isolation

- Job containers reach the internet only: private address ranges (including tunnel and container networks) and the device itself are blocked by a dedicated nftables table on each Linux device, and by a pf anchor on the Mac. Job networks have no IPv6. On the Mac a small gate container joins each job network first, because Apple's container tool makes the network's bridge only when a virtual machine joins and the pf rules can only cover a bridge that exists; the job starts once they do. Agents verify this with a probe container before accepting internet jobs.
- No host folders are mounted besides the job folder and the job's cache bucket. Containers are never privileged and run with `no-new-privileges` and CPU, memory, PID and time limits. The job's own container has no capabilities; helper services such as databases keep the few they need to set up their data folder (`CHOWN`, `SETUID`, `SETGID`, `DAC_OVERRIDE`, `FOWNER`; under Apple container they run in their own virtual machine without `NET_RAW`).
- The agent only touches containers, networks and volumes labelled `pcn.managed=true`.
- Secrets are stored encrypted on the hub, handed to a single job, redacted from logs (also when split across lines or encoded) and discarded afterwards.

## Device folders

| System | Location |
|---|---|
| macOS | `~/Library/Application Support/Private Compute Network/` |
| Windows | `C:\ProgramData\Private Compute Network\` |
| Linux | config `/etc/pcn/`, data `/var/lib/pcn/` |

Inside: `config` (device config, certificate), `cache` (bounded, LRU), `jobs` (only while a job runs), `logs` (rotated). Toolbox images live in the container runtime's own storage. `pcn doctor` shows what is where and how much space it takes.

## Roadmap

1. Core: hub, Linux agent, CLI, MCP, toolboxes `base` and `node`, tunnel, first real project.
2. macOS agent (Apple container) and menu bar app.
3. Learning forecast, `pcn estimate`, terminal UI, further projects, jobs split into parts.
4. Home Assistant integration, wake-on-LAN and shutdown, game and GPU lock on the PC.
5. Windows app, video jobs (NVENC), signed production artifacts, attack surface report.
6. Hardening: failure tests, long-run cleanup checks, documentation.
