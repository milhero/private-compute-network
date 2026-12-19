# Architecture

Private Compute Network (pcn) turns a handful of owned machines into one private compute pool. Test suites, builds and video renders are queued centrally and run on whichever device will finish them first, each in a fresh, isolated container. Results go back to the submitter; nothing accumulates on the devices.

## Components

| Component | Runs on | Responsibility |
|---|---|---|
| `pcn-hub` | a small always-on Linux host (container or VM) | registry, queue, scheduling, forecasts, blob store, certificate authority, API, audit log, wake-on-LAN |
| `pcn-agent` | every compute device (Linux, WSL2, macOS) | reports state, leases jobs, runs them in fresh containers, uploads logs and results, always cleans up, manages toolboxes and cache |
| `pcn` | everywhere | CLI, terminal UI (`pcn top`), MCP server (`pcn mcp`), local fallback |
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
- All API traffic uses mutual TLS. The hub runs its own small CA; devices join with a one-time, short-lived code and receive a certificate that carries their roles (`agent`, `client`, `observer`). Certificates renew automatically and can be revoked.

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
