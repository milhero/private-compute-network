# Setting up a pcn network

The order matters only in one place: the hub must exist before devices can join. Every address and
name below is an example; the scripts take them as options.

## 1. Build

```sh
make build            # dist/<os>-<arch>/pcn, pcn-agent and pcn-hub
make test
```

## 2. Hub

One machine is the hub: it keeps the queue, decides where a job runs and issues the certificates. It
can be one of the computers that run jobs, a machine that is always on, or a small Linux container of
its own. While the hub is off, `pcn run --wait` runs jobs on the machine they were started on.

### On one of your computers

```sh
pcn-hub init              # creates the certificate authority and the settings, prints the hub's address
pcn-hub service install   # starts the hub now and at every login (macOS, Linux with systemd)
pcn-hub code --name laptop --roles agent,client
```

The address is a name such as `https://pcn-1a2b3c4d.local:7443`. It comes from the certificate
authority, so it stays the same when the computer gets another address or the hub moves to another
machine. Devices on the same network find the hub by it with multicast DNS and accept the answer only
with the hub's certificate. Networks that keep their devices apart, as guest Wi-Fi often does, block
that; give the hub fixed addresses there: `pcn-hub init --hosts 192.168.1.20`.

A hub in your user account keeps its files in `~/Library/Application Support/Private Compute Network`
on a Mac, below `%LOCALAPPDATA%\Private Compute Network` on Windows and in `~/.config/pcn/hub` and
`~/.local/share/pcn/hub` on Linux. On Windows start it with `pcn-hub serve` and allow it on private
networks when the firewall asks.

### In a container, for example on a NAS

```sh
make image
docker compose -f deploy/docker/compose.yml up -d
docker compose -f deploy/docker/compose.yml exec hub pcn-hub code --name laptop --roles agent,client
```

The container uses the host's network, because multicast does not reach a container on a network of
its own.

### On a Linux host of its own, with a tunnel to a server

On Proxmox `deploy/proxmox/create-hub-lxc.sh` creates an unprivileged Debian container with a fixed
address. Inside it, as root:

```sh
deploy/hub/install-hub.sh --bin /root/pcn/bin \
  --lan-ip 192.168.178.30 --lan-net 192.168.178.0/24 \
  --vps-endpoint server.example.com:51820 [--vps-pubkey KEY]
```

This installs `pcn-hub` as a service, creates the certificate authority, prepares the WireGuard tunnel
to the server, sets the firewall (API port from the home network and, through the tunnel, from the
server only) and turns on automatic security updates. It prints the hub's tunnel key.

### Join codes

Join codes are made on the hub, here on the one from `install-hub.sh`:

```sh
runuser -u pcn-hub -- pcn-hub code --name pc --roles agent,operator
runuser -u pcn-hub -- pcn-hub code --name laptop --roles client,agent
```

Each code works once and expires (`--ttl`, default 15 minutes). The output contains the finished
`enroll` command including the CA fingerprint, which the device checks before it sends the code.

Roles: `agent` runs jobs, `client` may do everything (your own computers), `observer` reads state
without logs and may pause devices (Home Assistant), `operator` may in addition read every job with
its log and cancel any job, but not submit jobs or change secrets (computers with the desktop app),
`submit` may only submit and follow its own jobs.
A computer with the menu bar or tray app needs `operator` (or `client`) next to `agent`: the app sees
what the agent's certificate may see. A device that joined without it gets the role later with
`runuser -u pcn-hub -- pcn-hub grant pc operator`; its agent renews its certificate within a minute.
`--projects` limits a device to some projects: it submits and runs only their jobs and receives only
their secrets. `--tags` sets tags the device cannot drop from its own reports. Enrolling a name again
ends the certificates issued to it before.

### Backup and moving the hub

```sh
pcn-hub backup hub.tar.gz     # certificate authority, keys, settings, database; the hub may keep running
pcn-hub restore hub.tar.gz    # on the new machine, instead of init
```

The restored hub is the same hub: devices need no new code, and with discovery they find it by
themselves. Jobs that were waiting or running at the time of the backup are cancelled. Toolbox images
are left out unless `--toolboxes` is given. Whoever has the file can act as your hub and read the
stored secrets, so keep it like a password or encrypt it: `pcn-hub backup - | age -p > hub.age`.
Stop the old hub before you start the new one.

## 3. Server (Linux with Docker)

```sh
sudo deploy/vps/setup-vps.sh --bin ~/pcn/linux-amd64 --hub-pubkey KEY
```

It installs the agent as a service under its own user, the job isolation firewall, the tunnel
endpoint (only the hub's API is reachable through it) and lets the admin user update and restart the
agent without a password. Run it again any time; it only changes what differs. `--dry-run` shows what
it would do.

The server faces the internet, so it gets limited identities: the agent runs only jobs of the
server's own projects, and the command line may submit only those. Make both codes on the hub:

```sh
runuser -u pcn-hub -- pcn-hub code --name vps --roles agent --projects web-shop --tags vps
runuser -u pcn-hub -- pcn-hub code --name vps-cli --roles submit --projects web-shop
```

Then on the server:

```sh
sudo -u pcn pcn-agent enroll --hub https://10.86.0.1:7443 --name vps --tag vps --surface-probes --code ... --ca sha256:...
sudo systemctl start pcn-agent
pcn enroll --hub https://10.86.0.1:7443 --name vps-cli --code ... --ca sha256:...
```

Someone with root on the server can then use these identities, but reaches neither the jobs, logs and
secrets of other projects nor the toolboxes, and cannot hide the `vps` tag that `--offload` avoids.

Limits for jobs on this device live in `/etc/pcn/agent.yml` (`limits`, `cache_limit`; all settings
in [configuration.md](configuration.md)). `--surface-probes` lets the
hub ask the server to check the home connection from outside for the attack surface report
(`probes: true` in agent.yml); the places to check are set in the hub's `hub.yml` ([surface.md](surface.md)).

Updating later: copy new Linux binaries into `~/pcn-staging/` and run `sudo pcn-update`.

## 4. Other Linux machines and WSL2

`deploy/linux/install-agent.sh --bin DIR` does part 1 of the server setup (agent, service, isolation
firewall) without the tunnel. Enroll as above.

On a Windows PC, install Docker Engine inside a WSL2 distribution with systemd enabled (from
Docker's apt repository or `apt install docker.io`). If Docker Desktop is installed, turn its WSL
integration off for that distribution: Desktop's engine runs only while someone is signed in, and its
`docker` command would take the place of the distribution's own. Install the agent there, then run
`deploy/windows/setup-pc.ps1` in an elevated PowerShell. It starts the distribution at boot, so the
agent runs before anyone signs in, turns on Wake-on-LAN for the wired network card and prints the
`pcn wake` line for the hub. Waking, shutting down and the lock while gaming are described in
[power.md](power.md).

The Windows app (a window and a tray icon) is built on the PC with the .NET SDK:
`apps\windows\build.ps1 -Install` installs it for the current user and starts it
([apps/windows/README.md](../apps/windows/README.md)). It reports full-screen programs and the load of
all of Windows to the agent, which keeps new jobs off the PC while a game runs. Its settings page also
sets this PC's limits and how it behaves while someone uses it.

GPU jobs (`resources.gpu: true`, with `limits.gpu: true` in agent.yml) need the NVIDIA Container
Toolkit at version 1.17.8 or later: older versions can be attacked by the image of a job. Keep it up
to date with the system updates.

## 5. Mac (Apple container)

Needs Apple silicon, macOS 26 or later and [Apple container](https://github.com/apple/container/releases)
installed and started (`container system start`). Every job runs in its own small virtual machine.
Run the installer as your own user; it asks for the admin password for the system parts:

```sh
deploy/macos/install-agent.sh --bin dist/darwin-arm64
```

It installs `pcn` and `pcn-agent` to `/usr/local/bin`, adds the pf anchor `com.apple/pcn` (kept loaded
by the LaunchDaemon `pcn.isolation`) and the LaunchAgent `pcn.agent`. The anchor blocks the job
networks from every private address and from the Mac itself, which includes the Mac's own DNS
forwarder, so enroll with public resolvers for jobs and a home address that jobs must not reach:

```sh
pcn-agent enroll --hub https://HUB:7443 --name mac --code CODE --ca sha256:... \
  --dns 9.9.9.9 --dns 1.1.1.1 --probe-target ROUTER_IP:80
launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/pcn.agent.plist
pcn-agent check
```

The Mac app (a window, a settings window and a menu bar icon) is built on the Mac with Xcode:
`apps/macos/build.sh --install` builds the app, replaces the copy in `/Applications` and opens it ([apps/macos/README.md](../apps/macos/README.md)). It reports to the agent
when someone works at the Mac or plays full screen, and its This Mac settings set the Mac's limits and
how it behaves while it is in use.

The Mac needs arm64 toolboxes: `ENGINE=container images/build.sh base`, then `node` (see
`images/README.md`). A Mac reaching home through a WireGuard tunnel needs the hub's address as a /32
in the tunnel's `AllowedIPs`, because other networks often use the same 192.168.178.0/24 range.

## 6. Checking

```sh
pcn doctor            # identity, hub, container runtime
pcn devices           # who is online, isolated, busy
pcn run test --wait   # in a project with .pcn.yml
```

A device joins jobs with internet access only after its isolation check passed: a probe container must
fail to reach the hub, the device itself (its address in the probe's network) and every address in
`probe_targets` of `agent.yml`. Until then it takes jobs
with `network: none` only, and `pcn devices` shows `isolated: no`.

## Ports and addresses used

| What | Default | Where to change |
|---|---|---|
| hub API | 7443/tcp | `pcn-hub init --listen`, `install-hub.sh --port` |
| finding the hub | 5353/udp, multicast on the local network | `discovery` in `hub.yml` |
| tunnel | 51820/udp on the server | `setup-vps.sh --wg-port`, `install-hub.sh --vps-endpoint` |
| tunnel addresses | 10.86.0.1 hub, 10.86.0.2 server | `--wg-ip`, `--hub-wg-ip`, `--vps-wg-ip` |
| job networks | 10.213.0.0/16, one /24 per job | `--pool` of the installer and of `pcn-agent enroll` (both must match), `network_pool` in `agent.yml` |
| local API for desktop apps | 127.0.0.1:7444 | `local_api` in `agent.yml` |
| job networks on a Mac (IPv6) | fd00:7063:6e00::/48, one /64 per job | `--pool6` and `network_pool_v6` in `agent.yml` |
