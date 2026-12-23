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
pcn-hub invite            # shows a code for the first computer, see "Adding devices"
```

The address is a name such as `https://pcn-1a2b3c4d.local:7443`. It comes from the certificate
authority, so it stays the same when the computer gets another address or the hub moves to another
machine. Devices on the same network find the hub by it with multicast DNS and accept the answer only
with the hub's certificate. Where multicast does not get through, for example into containers or a WSL
distribution, give a device the address instead: `--hub https://192.168.1.20:7443`. It has to stay the
same then. `pcn-hub init --hosts 192.168.1.20` makes a hub with fixed addresses from the start.

A hub in your user account keeps its files in `~/Library/Application Support/Private Compute Network`
on a Mac, below `%LOCALAPPDATA%\Private Compute Network` on Windows and in `~/.config/pcn/hub` and
`~/.local/share/pcn/hub` on Linux. On Windows start it with `pcn-hub serve` and allow it on private
networks when the firewall asks.

### In a container, for example on a NAS

```sh
make image
docker compose -f deploy/docker/compose.yml up -d
docker compose -f deploy/docker/compose.yml exec hub pcn-hub invite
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

### Adding devices

A device joins with a code and is let in with a number:

1. `pcn invite` on a computer that may manage devices, or `pcn-hub invite` on the hub, asks what the
   new device is for and shows a code such as `K7QM-2FXD-9PLA-WX3B`.
2. On the new device, type the command shown next to it: `pcn-agent join CODE` where jobs run,
   `pcn join CODE` where they are only sent. It finds the hub on the local network, takes the
   computer's name and shows a number with six digits.
3. Type the number where the code was made. The device is in.
4. `pcn invite` offers a small first job for a device that runs jobs. It takes the way of every job, so
   when it comes back, yours can run there too. `pcn hello NAME` does the same at any time.

The desktop apps do the same under Settings, Network, Manage devices, and [`pcn ui`](browser.md) in the
browser under Manage devices.

`pcn-agent join` first tries on the device what jobs need: the container runtime, the isolation and
looking up names. Jobs cannot reach the home network, so they cannot ask a router for names either.
Where that is the device's resolver, they get 9.9.9.9 and 1.1.1.1 instead; `--dns` sets others.
`pcn-agent check` repeats all this later. The service from the installer waits for the device to join
and starts by itself.

The number is made from the new device's key, so it fits only the device in front of you. After three
wrong ones the invitation ends. A code is for one device and is valid for 15 minutes (`--ttl`). It is
never sent: device and hub prove to each other that they know it, and somebody who answers in the
hub's place learns nothing they could use. Show it to nobody all the same: a stranger who has it could
take the new device into a network of their own. If a device says that it is in and the other side
still waits for it, that has happened. When the hub is not on the new device's network, the
command contains its address (`--hub`).

The first computer that sends jobs may add and remove devices from then on, others only when they are
invited with `--admin`. `pcn remove DEVICE` ends a device's certificates at once. On the hub,
`pcn-hub grant DEVICE admin` gives that right to a device that is already in, and
`pcn-hub grant --remove DEVICE admin` takes it back. It needs the role `client`, because whoever
lets devices in could also let one in that may do everything; `pcn-hub grant DEVICE client,admin` gives
both.

On a Mac one invitation covers running and sending jobs. On Linux and Windows the agent has an
identity of its own, so such a computer is invited twice, for example as `pc` and `pc-cli`.

In scripts, `--for run|send|both|home-assistant` answers the question and `pcn confirm NUMBER` lets
the device in. On the hub from `install-hub.sh`, run the commands as its user: `runuser -u pcn-hub -- pcn-hub invite`.

Home Assistant joins the same way, see [home-assistant.md](home-assistant.md#joining-the-network).
`pcn-hub code` makes a code that needs no number, bound to one name, for programs that join by
themselves.

Roles: `agent` runs jobs, `client` may do everything (your own computers), `observer` reads state
without logs and may pause and wake devices (Home Assistant), `operator` may in addition read every
job with its log and cancel any job, but not submit jobs or change secrets (computers with the desktop app),
`submit` may only submit and follow its own jobs, `admin` may add and remove devices.
A computer with the menu bar or tray app needs `operator` (or `client`) next to `agent`: the app sees
what the agent's certificate may see. `--for run --app` invites such a device; without `--app` it gets
`agent` alone, which is what a server should have. A device that joined without it gets the role later
with `runuser -u pcn-hub -- pcn-hub grant pc operator`; its agent renews its certificate within a
minute.
`--projects` limits a device to some projects: it submits and runs only their jobs and receives only
their secrets. `--tags` sets tags the device cannot drop from its own reports.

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
server's own projects, and the command line may submit only those. Make an invitation for each on the
hub:

```sh
runuser -u pcn-hub -- pcn-hub invite --for run --projects website --tags vps
runuser -u pcn-hub -- pcn-hub invite --for send --projects website
```

Then on the server, with the hub's address in the tunnel:

```sh
sudo pcn-agent join CODE --hub https://10.86.0.1:7443 --name vps --tag vps --surface-probes
pcn join CODE --hub https://10.86.0.1:7443 --name vps-cli
```

Someone with root on the server can then use these identities, but reaches neither the jobs, logs and
secrets of other projects nor the toolboxes, and cannot hide the `vps` tag that `--offload` avoids.

Limits for jobs on this device live in `/etc/pcn/agent.yml` (`limits`, `cache_limit`; all settings
in [configuration.md](configuration.md)). `--surface-probes` lets the
hub ask the server to check the home connection from outside for the attack surface report
(`probes: true` in agent.yml); the places to check are set in the hub's `hub.yml` ([surface.md](surface.md)).

Updating later: copy new Linux binaries into `~/pcn-staging/` and run `sudo pcn-update`.

## 4. Other Linux machines and WSL2

```sh
sudo ./pcn-agent service install     # from the folder with pcn and pcn-agent
sudo pcn-agent join CODE
```

The first command copies the programs to `/usr/local/bin` (those a package put into `/usr/bin` stay
there), makes the user `pcn`, loads the firewall rules that keep jobs off your network and starts the
agent, now and after every restart. It needs Docker and nftables. `--dry-run` shows what it would do,
`sudo pcn-agent service uninstall` takes it back.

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
Run this as your own user, without sudo; it asks for the admin password for the system parts:

```sh
./pcn-agent service install     # from the folder with pcn and pcn-agent
pcn-agent join CODE
```

The first command copies the programs to `/usr/local/bin` (Homebrew's stay where they are), adds the
LaunchAgent `pcn.agent` and the pf anchor `com.apple/pcn`, kept loaded by the LaunchDaemon
`pcn.isolation`. The anchor blocks the job networks from every private address and from the Mac itself.
`--dry-run` shows what it would do, `pcn-agent service uninstall` takes it back.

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
| job networks | 10.213.0.0/16, one /24 per job | `--pool` of `pcn-agent service install` and of `pcn-agent join` (both must match), `network_pool` in `agent.yml` |
| local API for desktop apps | 127.0.0.1:7444 | `local_api` in `agent.yml` |
| pages of `pcn ui` | 127.0.0.1, a free port | `pcn ui --port` |
| job networks on a Mac (IPv6) | fd00:7063:6e00::/48, one /64 per job | `--pool6` and `network_pool_v6` in `agent.yml` |
