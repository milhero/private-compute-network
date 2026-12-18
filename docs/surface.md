# Attack surface report

pcn connects the server, the home network and the devices. The hub therefore checks regularly
which TCP ports can be reached from the internet, compares them with the ports that are meant to be
open and reports every change: in Home Assistant (a sensor and the event `pcn_surface_changed`), in
`pcn top`, with `pcn surface`, and in the audit log.

## Who checks what

A check only means something from the outside.

- **The server** is checked by the hub itself. The hub sits at home, so its connections come from
  the home connection like anybody else's.
- **The home connection** is checked by the agent on the server, which is outside. The hub sends the
  request with the heartbeat answer; the agent checks and sends back the open ports. The agent
  does this only when its `agent.yml` says `probes: true` and one check at a time.

Only public addresses are checked, from either side. A name that also resolves to a private, local,
shared or reserved address (split DNS, for example) has those addresses listed as not checked; the
hub never scans the home network. A new check on request waits at least a minute after the last one.

A port counts as open when a TCP connection is accepted. Nothing is sent and the connection is
closed at once, one connection per port and check; login guards such as fail2ban in their default
settings do not count that as a failed login. UDP (WireGuard, for example) cannot be checked this
way and is not part of the report.

An address the checking side has no route to (IPv6 on a hub without IPv6) is listed as not checked
and the place counts as failed, instead of all its ports counting as closed. To leave IPv6 out on
purpose, list the IPv4 address in `hosts` instead of the name.

## Setup

In `hub.yml`:

```yaml
surface:
  every: 6h            # time between checks, at least 10m; 0 turns them off   [6h]
  ports: 1-65535       # ports to check, e.g. "1-1024,3000-3100,8123"         [1-65535]
  timeout: 1500ms      # per connection                                       [1500ms]
  parallel: 200        # connections at the same time                         [200]
  targets:
    - name: vps
      hosts: [server.example.org]       # names resolve to all IPv4 and IPv6 addresses each time
      expect: [22, 80, 443]
    - name: home
      hosts: [yourbox.myfritz.net]      # the home connection's DNS name
      from: vps                         # checked by the agent of this device
      expect: []
```

and in the server's `agent.yml` (or enroll the server with `pcn-agent enroll --surface-probes`):

```yaml
probes: true
```

Restart the hub (`systemctl restart pcn-hub`) and the agent. The first check runs two minutes after
the hub starts, then every `every`. `pcn surface --check` starts one at once and waits for it.

A full check of all ports takes a few minutes per address, because every port that a firewall
drops costs the full `timeout`. Fewer ports or a shorter timeout make it faster.

## What counts as a change

For each target and address family (IPv4, IPv6) the hub compares the open ports with the check
before. A new address alone (the provider hands out a new IPv4) is no change; a port that opens or
closes is. The report also notes when a check starts or stops failing (a name that no longer
resolves, the server's agent offline) and when a device is enrolled or removed. On the very first
check it lists every open port that is not expected.

Each check is kept (the last 50) and recorded in the audit log when something changed.

## Reading the report

```sh
pcn surface
```

```
checked 2026-12-18 14:02 (2h00m ago), next in 4h00m

vps (from hub), meant to be open: 22, 80, 443
  198.51.100.7                            open 22, 80, 443, 3001   NOT EXPECTED 3001
  2001:db8::7                             open 22   closed but expected 80, 443

home (from vps), meant to be open: none
  203.0.113.4                             open none

enrolled devices: homeassistant, mac, pc, vps

changes since the check before:
  vps IPv4: port 3001 now open (not expected)
```

`GET /v1/surface` returns the same as `SurfaceReport` (roles client and observer);
`POST /v1/surface/check` starts a check. Every finished check is also pushed on the event stream
as `surface.updated`.
