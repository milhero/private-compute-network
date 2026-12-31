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

The smallest network is two computers. One of them runs the hub next to its agent:

```
  first computer                      second computer
  pcn-hub, pcn-agent, pcn  ◄────────  pcn-agent, pcn
```

- The hub has a name on the local network, `pcn-<id>.local`, and the devices look it up over multicast DNS each time they connect. So it may move to another address, or another Wi-Fi.
- All API traffic uses mutual TLS. The hub runs its own small CA; devices join with a one-time, short-lived code and receive a certificate that carries their roles. A person lets each one in by typing the number it shows, which is made from its key ([setup.md](setup.md#2-adding-devices)). A certificate is valid for 90 days, a device replaces it once it is a week old, and it can be revoked.

A hub on a machine that is always on, and a rented server as one more device, look like this:

```
  rented server: pcn-agent (capped), pcn
       │
       │  WireGuard tunnel, opened by the hub
       │
  ─────┼──────────────── home network ────────────────
       │
    pcn-hub ◄───── laptop, desktop PC (woken by the hub), Home Assistant
```

- Through the tunnel the server reaches only the port of the hub's API; nothing is routed into the home network, and no port is opened at home.

## Jobs side by side

With `limits.max_jobs: 0` a device takes as many jobs as it has room for. The hub decides that each
time, from what the device reports every ten seconds. The first job needs only to fit the limits;
another one starts beside it while

- the cores the jobs will likely keep busy stay within the device's CPU limit (10 % more at most),
- the processor is less than 85 % busy,
- the memory the jobs will likely use stays within the memory limit, and
- that memory is free right now, with 2 GB left over. For a PC with the agent in WSL the free memory
  of Windows counts too, which the desktop app reports, so a browser with many tabs or a game's
  launcher keeps its memory.

What a job will likely use follows from its earlier runs, see below. It still may use all it asks for.
A number above 0 in `limits.max_jobs` is a fixed limit. The jobs then only have to fit the memory limit
and 1.5 times the CPU limit, whatever else the device does.

### What a job asks for, and what it needs

A new project guesses its `cpus` and `memory`, usually too high. So the hub goes by what it sees:

- **Cores** are a wish. A device with fewer takes the job too, with all it has; its forecast is longer when
  earlier runs used more cores than that. Beside other jobs it counts with the cores its busiest run kept
  busy on average and a margin: twice as many after the first successful run, 1.5 times after the second,
  1.2 times from the third on, and never more than it asks for.
- **Memory** counts as asked for until a run was measured. After the first successful one the hub plans with
  twice what it used, after the second with 1.6 times, from the third on with 1.3 times the highest of them,
  and never with more than the job asks for. Then a device that gives jobs less than asked for may take it.
- **When that was not enough**, because the job ran out of memory where it got less than it asked for, it goes
  back to the queue by itself and runs where it gets all of it. The hub remembers this for the job's later runs.
- **When a device cannot get the job's toolbox**, for instance because nobody built it for its processor, the job
  goes to another device, and for half an hour no other job with that toolbox is sent there.
- **A time limit** counts too: a device where the job would likely run into its `timeout` is left out as long as
  another one makes it in time. Where the job was already done in time it may take all of its `timeout` again,
  elsewhere nine tenths of it.

A job goes back at most as often as any job may be tried, and never when a person put it on that device.

### How long it takes

The forecast for a device is the weighted median of the job's last 20 runs there, recent ones first. Without
runs there it converts those from other devices by their benchmark. That is what is *usual*. On top come what the
other jobs beside it cost, what other programs do, and what the sensors tell. Each of them is
named with the minutes it adds, so that "12 min" reads "usually 8 min, +4 min from other programs (60 %)".

What other programs do right now counts for five minutes, because at a computer someone works at a peak is
mostly over by then. For the rest of the run the average of the last hour counts, so that a server that is always
busy is seen as such.

How sure a forecast is follows from how much the runs differ, not only from their number: *high* takes three
runs on that device of which the slow ones take at most twice as long as the quick ones. A job that never
succeeded has no usual time; its forecast says so and is always *low*.

While a job runs the hub looks again: of the earlier runs only those count that took at least as long as this one
already does. The apps show when it will likely be done, how much later than usual that is, and in the tooltip
when at the latest in nine of ten cases.

A job that waits says for which device and why, and when it will likely be its turn: once the jobs that run
there, and those that wait before it, leave enough cores and memory for it. A reason that will not go away by
waiting comes first.

Small jobs may pass a large one that waits, as long as there is room for them and not for it. After ten minutes
that ends: then nothing starts on the device it waits for that would put its turn off.

Times are the hub's. In WSL a computer's clock may lose up to a tenth; the hub sees that by when a job started
and ended, and corrects the times the device measured.

### By hand

A person may overrule the forecast for a waiting job: name its device, move it before all others, or start it
although the device is paused, in use or full. A job at the front keeps its device free: the hub gives that
device nothing else until the job started. What cannot work is refused with the reason: another processor
architecture, missing isolation, too little memory, a device that is off and cannot be woken.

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
show the numbers. Past run times count as if each run had been alone, so a crowded evening does not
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
| Windows | `%LOCALAPPDATA%\Private Compute Network\`; the agent's are in the WSL distribution, as on Linux |
| Linux | `/etc/pcn/` and `/var/lib/pcn/` for the agent, `~/.config/pcn/` and `~/.local/share/pcn/` for you and a hub of your own |

Inside: `config` (device config, certificate), `cache` (bounded, LRU), `jobs` (only while a job runs), `logs` (rotated). Toolbox images live in the container runtime's own storage. `pcn doctor` shows what is where and how much space it takes.

## What a job costs on top

Measured on a home network with a desktop PC, a MacBook and a rented server:

| | |
|---|---|
| Queue | about 0.2 s when a device is free |
| Files | 0.06 s for 0.5 MB, 0.9 s for 19 MB within the home network |
| Container | about 0.1 s with Docker, 1.1 s with Apple container, where a virtual machine starts |

So a job of a few seconds is not worth sending away, and one of a few minutes is. `pcn estimate <job>` shows
the forecast without running it.

## Where to look for holes

For a security review, these are the promises to break:

- A job reaches nothing at home: not the router, the hub, other devices or the one it runs on, over IPv4, IPv6 or DNS.
- It reaches no other job, none of its services and files, and nothing of it is left when it ends.
- A certificate allows what its roles say, and nobody gets one without a person who lets them in.
- A server on the tunnel, taken over completely, reaches the hub's API and nothing else at home.
- pcn puts a secret into no log, result or cache, and gives it to no job that does not name it.
- A result that somebody changed after the hub signed it does not pass `pcn verify`.

Running devices can be compared with this repository through `nft list ruleset`, on a Mac `sudo pfctl -a com.apple/pcn -sr`, and
`pcn surface`. A certificate with the role `submit` is enough to try all this from inside of a job. [SECURITY.md](../SECURITY.md)
says where to report what you find.
