# Setting up a pcn network

The programs are `pcn` (the command line), `pcn-agent` (runs jobs) and `pcn-hub` (keeps the queue, decides
where a job runs and issues the certificates).

| | |
|---|---|
| Mac with the app | open [Private-Compute-Network.dmg](https://github.com/milhero/private-compute-network/releases/latest/download/Private-Compute-Network.dmg), drag the app to Applications, start it and click *Set up…* |
| Windows with the app | run [Private-Compute-Network-Setup.exe](https://github.com/milhero/private-compute-network/releases/latest/download/Private-Compute-Network-Setup.exe) ([for ARM](https://github.com/milhero/private-compute-network/releases/latest/download/Private-Compute-Network-Setup-arm64.exe)) and click *Set up…* |
| Mac, Linux | `curl -fsSL https://raw.githubusercontent.com/milhero/private-compute-network/main/install.sh \| sh` |
| Debian, Ubuntu | `sudo apt install ./pcn_VERSION_linux_amd64.deb` with the file from the [latest release](https://github.com/milhero/private-compute-network/releases/latest) |

The first two bring the programs along and make them commands. *Set up…* opens a terminal with `pcn setup`,
the next step below. A server or a computer that only sends jobs needs no app.

The apps are not signed yet, so both systems warn before the first start. On a Mac, open the app once, then choose
*Open Anyway* in System Settings, Privacy & Security. On Windows, choose *More info*, then *Run anyway*.
`checksums.txt` of the [release](https://github.com/milhero/private-compute-network/releases/latest) has the
SHA-256 of every file, and `gh attestation verify FILE --repo milhero/private-compute-network` shows that GitHub
built it from this repository.

The same again installs a newer version, and the hub and the agent on that computer start again with it.
Update the computer with the hub first. `make build` puts programs of your own into `dist/<os>-<arch>/`;
keep the three in one folder.

Every address and name below is an example.

## 1. The first computer

```sh
pcn setup
```

It asks whether you have a network already and what this computer is for: running jobs, sending them, or
both. Then it starts the hub, sets up the agent, gives both their certificates and runs a small first
job. It prints every program it runs, and asks for your password only for the parts that need it: the
service of the agent and the firewall rules that keep jobs off your network.

What has to be there before:

| | to run jobs | to send them |
|---|---|---|
| Mac | Apple silicon, macOS 26 or later, [Apple container](https://github.com/apple/container/releases) 1.6 or later, started once with `container system start`; after a restart the agent starts it by itself | any Mac with Git (`xcode-select --install`) |
| Linux | Docker and nftables, systemd | Git |
| Windows | Windows 11 with [WSL](https://learn.microsoft.com/windows/wsl/install) 2.4.4 or later; `pcn setup` installs it if it is missing | [Git](https://git-scm.com/downloads/win) |

The hub starts by itself from then on. What the systems ask on the way:

- A Mac asks once whether `pcn-hub` and `pcn-agent` may find devices on the local network. Allow both, or
  your computers do not find each other. The place to change it is System Settings, Privacy & Security,
  Local Network.
- Windows asks whether `pcn-hub` may make changes, for the start and for the firewall. The firewall lets
  others in on private networks only, and Windows calls every new Wi-Fi public: change that for your own
  in Settings, Network & internet. The agent on the same PC comes from the network of WSL, so a second rule
  lets in the addresses that WSL uses (172.16.0.0/12), but not over Wi-Fi.

The hub does not need a machine of its own. It can be a laptop: while the hub is off, `pcn run --wait`
runs jobs on the machine they were started on. Where it runs all the time, for example on a server at
home, see [a hub elsewhere](#3-a-hub-elsewhere).

## 2. Adding devices

1. On a computer that may manage devices: `pcn invite`. It asks what the new one is for and shows a
   code such as `K7QM-2FXD-9PLA-WX3B`.
2. On the new one: `pcn setup CODE`. It finds the hub on the local network, takes the computer's name
   and shows a number with six digits.
3. Type the number where the code was made. The device is in.
4. `pcn invite` offers a small first job for a device that runs jobs. It takes the way of every job, so
   when it comes back, yours can run there too. `pcn hello NAME` does the same at any time.

The desktop apps do the same under Settings, Network, Manage devices, and [`pcn ui`](browser.md) in the
browser under Manage devices.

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

Where the agent has an account of its own, on Linux and in WSL, a computer that runs jobs and sends them
gets two identities from one invitation: `pc` for the agent and `pc-cli` for you. `pcn remove` with either
name removes both. On Linux the agent may only run jobs. On Windows it may do what you may, because the
desktop app works through it. On a Mac one identity does both.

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

### What `pcn setup` runs

Each part is a command of its own, for a machine that needs other settings or for scripts:

```sh
pcn-agent service install     # the agent as a service, with the firewall rules; on Linux with sudo
pcn-agent join CODE           # lets the agent in; on Linux with sudo
pcn join CODE                 # lets a computer in that only sends jobs
```

`pcn-agent service install` copies the programs to `/usr/local/bin` (those from a package or from
Homebrew stay where they are) and starts the agent, now and after every restart. `--dry-run` shows
what it would do, `pcn-agent service uninstall` takes it back.

- On Linux it makes the user `pcn` and loads the firewall rules that keep jobs off your network.
- On Windows it does the same in a WSL distribution of its own, see [Windows](#windows).
- On a Mac it adds the LaunchAgent `pcn.agent` and the pf anchor `com.apple/pcn`, kept loaded by the
  LaunchDaemon `pcn.isolation`. The anchor blocks the job networks from every private address and from
  the Mac itself.

`pcn-agent join` first tries on the device what jobs need: the container runtime, the isolation and
looking up names. Jobs cannot reach the home network, so they cannot ask a router for names either.
Where that is the device's resolver, they get 9.9.9.9 and 1.1.1.1 instead; `--dns` sets others.
`pcn-agent check` repeats all this later. The service from the installer waits for the device to join
and starts by itself.

## 3. A hub elsewhere

The hub keeps the queue, decides where a job runs and issues the certificates. `pcn setup` puts it on
the first computer. On a machine that is always on, start it there instead and let every computer join.

### On any computer

```sh
pcn-hub init              # creates the certificate authority and the settings, prints the hub's address
pcn-hub service install   # starts the hub now and with the computer, on a Mac when you log in
pcn-hub invite            # shows a code for the first computer: pcn setup CODE
```

The address is a name such as `https://pcn-1a2b3c4d.local:7443`. It comes from the certificate
authority, so it stays the same when the computer gets another address or the hub moves to another
machine. Devices on the same network find the hub by it with multicast DNS and accept the answer only
with the hub's certificate. Where multicast does not get through, for example into containers, give a
device the address instead: `--hub https://192.168.1.20:7443`. It has to stay the
same then. `pcn-hub init --hosts 192.168.1.20` makes a hub with fixed addresses from the start.

A hub in your user account keeps its files in `~/Library/Application Support/Private Compute Network`
on a Mac, below `%LOCALAPPDATA%\Private Compute Network` on Windows and in `~/.config/pcn/hub` and
`~/.local/share/pcn/hub` on Linux.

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

## 4. A server on the internet

For a server that runs jobs but must not be trusted with everything:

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

## 5. Notes for each system

### Windows

Jobs run in WSL2. `pcn-agent service install`, which `pcn setup` runs, makes a WSL distribution of its own
for them: `pcn`, a small Debian with Docker that takes security updates by itself. Your other
distributions and Docker Desktop stay as they are. A scheduled task without a window keeps it running
from the start of Windows, also when nobody is signed in.

`pcn-agent.exe` hands its other commands on to the agent in there, so `pcn-agent check` works as on Linux.
To look around yourself: `wsl -d pcn`. The settings are in `/etc/pcn/agent.yml` there. The agent asks
Windows for the address of the hub, because multicast does not reach WSL. `pcn-agent service uninstall`
stops it and keeps the distribution; `wsl --unregister pcn` deletes that with everything in it.

To let the hub wake a PC, run `deploy/windows/setup-pc.ps1` in an elevated PowerShell. It turns on
Wake-on-LAN for the wired network card and prints the `pcn wake` line for the hub. Waking, shutting down
and the lock while gaming are described in [power.md](power.md).

An agent in a distribution you look after yourself works as well: set it up in there as on Linux, then
run `setup-pc.ps1 -Distro NAME`, which keeps it running and connects the Windows app. If Docker
Desktop is installed, turn its WSL integration off for that distribution.

The Windows app (a window and a tray icon) comes with the installer, for the current user alone and without
an administrator. Removing it in Settings, Apps also takes the hub and the agent off the PC; it asks
before it deletes the WSL distribution. To build the app yourself, see
[apps/windows/README.md](../apps/windows/README.md). It reports full-screen programs and the load of
all of Windows to the agent, which keeps new jobs off the PC while a game runs. Its settings page also
sets this PC's limits and how it behaves while someone uses it.

GPU jobs (`resources.gpu: true`, with `limits.gpu: true` in agent.yml) need the NVIDIA Container
Toolkit at version 1.17.8 or later: older versions can be attacked by the image of a job. Keep it up
to date with the system updates.

### Mac

Every job runs in its own small virtual machine.

The Mac app (a window, a settings window and a menu bar icon) comes as a disk image. When `pcn` is not a
command yet, *Set up…* links the programs in the app to `/usr/local/bin`, so keep the app where it is
afterwards. To build it yourself, see [apps/macos/README.md](../apps/macos/README.md). It reports to the agent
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
| job networks | 10.213.0.0/16, one /24 per job | `network_pool` in `agent.yml`, then `pcn-agent service install` again for the firewall. Before the device is in a network: `--pool` of `pcn-agent service install` and of `pcn-agent join` |
| local API for desktop apps | 127.0.0.1:7444 | `local_api` in `agent.yml` |
| pages of `pcn ui` | 127.0.0.1, a free port | `pcn ui --port` |
| job networks on a Mac (IPv6) | fd00:7063:6e00::/48, one /64 per job | `--pool6` and `network_pool_v6` in `agent.yml` |