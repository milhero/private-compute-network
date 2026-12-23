# Waking, shutting down and sharing a PC

A PC that people also use for games or their own GPU work can lend its spare time to pcn. Three
rules keep that from getting in the way:

- The hub can wake the PC with Wake-on-LAN, but only when someone presses wake or automatic
  waking is switched on for that PC. Both are off until set.
- The hub shuts a PC down again only if it woke it itself, the PC then sat idle, and nobody signed
  in meanwhile. A PC someone turned on themselves stays on.
- While a game or other heavy program runs, the PC takes no new jobs, and a job that was already
  running continues with fewer cores.

## Battery and sleep

On battery a laptop takes no new jobs, except those sent to it by name with `pcn run --device`; a job that
already runs goes on. `presence.battery: true` in agent.yml changes that.

A machine on mains power does not go to sleep by itself while it runs a job; on battery it
sleeps as usual, and the hub gives the job to another device. Closing the lid can still put a laptop
to sleep. On Linux `install-agent.sh` adds the polkit rule this needs, except in virtual machines.

## Waking

Tell the hub how to wake the PC once (`deploy/windows/setup-pc.ps1` prints the values):

```sh
pcn wake pc --mac AA:BB:CC:DD:EE:FF --broadcast 192.168.1.255
```

Then `pcn wake pc`, the wake button in the menu bar app or in Home Assistant sends the signal. The
hub sends it from its own network, so it must share the PC's network (a Proxmox container on a
bridged network does).

`pcn wake pc --auto on` lets the hub wake the PC by itself when queued work finishes clearly sooner
there: the time saved has to exceed the PC's boot time and two minutes. The hub measures the boot
time from the signal to the first heartbeat and uses it in every forecast (`pcn estimate` shows a
sleeping PC with "asleep, wakes in about ..."). A job held for a waking PC goes elsewhere after five
minutes if the PC does not come up.

`pcn wake pc --pause 3h` suspends automatic waking for that long, `--pause 0` ends the pause; the switch
itself stays on. Waking by hand works meanwhile. A single job is kept from waking anything with
`pcn run --no-wake`.

`pcn wake pc --off` forgets the MAC address and stops all waking.

## Shutting down

A PC the hub woke is asked to shut down once it has had no job for its idle time (15 minutes,
`pcn wake pc --idle-off 30m`) and no queued job could use it. The agent then checks again: no job
running, nobody signed in. Only then does it run the command in `presence.shutdown` of
`agent.yml`. Under WSL2 that is `shutdown.exe /s /t 30` by default; elsewhere it is empty, which
refuses every shutdown.

As soon as the agent sees someone signed in, it tells the hub, and the hub no longer counts the PC
as woken by it. `pcn-agent check` shows what the agent sees; "cannot tell" means the PC is never
shut down.

## Games and GPU work

The agent looks at the machine with every heartbeat. New jobs stop while one of these holds, and
start again after two quiet minutes (`calm`):

- the GPU is busier than `gpu_percent` for a few samples in a row, not counting pcn's own GPU jobs:
  an NVIDIA GPU 40 % for two samples, a Mac's 70 % for three, since it also draws the screen;
- a program from `processes` runs, for example `train.py` or `blender.exe`;
- the desktop app reports a full-screen program in front (`fullscreen`), which catches lighter
  games too.

Office work, browsing and video do not block. A job that runs when a game starts is limited to
`throttle_cpus` cores at the lowest CPU weight until the machine is calm again.

```yaml
# agent.yml
presence:
  gpu_percent: 40
  processes: [train.py]
  fullscreen: true
  throttle_cpus: 2
  calm: 2m
  shutdown: [/mnt/c/Windows/System32/shutdown.exe, /s, /t, "30"]
```

## What the agent reads

Only this: the GPU load from `nvidia-smi` or a Mac's `ioreg`, the names of running programs (from `/proc`, and under
WSL2 from `tasklist.exe`), whether an Explorer shell runs (someone is signed in to Windows), and
what the desktop app reports through `POST /v1/local/presence`. Nothing of it leaves the machine
except the reason for a block ("gaming", "GPU busy (85 %)", "train.py running") and whether
someone is signed in.

The desktop apps send that report every 20 seconds while the agent answers: whether a full-screen
program is in front and how long the last keyboard or mouse input is ago. The Mac app reads both
from the window server (the size and owner of the front app's windows, never their titles or
contents, so it needs no screen recording permission). The Windows app also sends the PC's CPU
load, which the agent in WSL2 cannot see; the Mac agent measures its own.
