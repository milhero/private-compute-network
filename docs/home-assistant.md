# Home Assistant

The integration in `custom_components/pcn` shows every pcn device in Home Assistant, lets you pause and
wake devices, and fires an event when a job ends. It talks to the hub directly over mutual TLS with its
own certificate and the `observer` role: it reads devices and jobs (without commands, environment and
logs), pauses and resumes devices, sends Wake-on-LAN through the hub and switches automatic waking. It
cannot submit, cancel or read logs.

It polls the hub every 10 seconds (devices, recent and active jobs, health). Nothing in the
integration is fixed to a network: address, CA and name come from joining.

## Requirements

- Home Assistant 2026.10 or newer (tested with 2026.10 and 2026.12). No extra Python packages; `cryptography` and `aiohttp` ship
  with Home Assistant.
- The hub API port (default 7443) reachable from Home Assistant. `install-hub.sh` opens it for the
  home network.
- For the install script: the "Terminal & SSH" add-on with a key or password you can log in with.

## Install

With [HACS](https://hacs.xyz): in HACS open the menu with the three dots, Custom repositories, add
`https://github.com/milhero/private-compute-network` as an integration, then download Private Compute
Network and restart Home Assistant. HACS shows updates like those of any other integration.

Without HACS, from the repository on your computer:

```sh
deploy/homeassistant/install.sh --host HA_HOST --user SSH_USER [--port 22] [--identity ~/.ssh/KEY]
```

The script packs `custom_components/pcn`, copies it over ssh to
`/config/custom_components/pcn` and moves the previous copy to `/config/.pcn-backup/<time>/` (the
newest three stay, `--keep N` changes that). It needs neither rsync nor SFTP on the add-on.
`--dry-run` shows what it would do. Run it again to update.

Restart Home Assistant afterwards (Settings > System > Restart, or `ha core restart` in the add-on).
New code is loaded only on restart.

Or copy the folder `custom_components/pcn` into `custom_components` of the Home
Assistant configuration by any means (Samba, File editor) and restart.

## Joining the network

Home Assistant joins like any device, with a code and a number ([setup.md](setup.md#2-adding-devices)):

1. Make an invitation for Home Assistant: `pcn invite` on a computer that may manage devices,
   `pcn-hub invite` on the hub, or Settings, Network, Manage devices in the desktop apps. It shows a code.
2. In Home Assistant, open Settings > Devices & services. A hub on the same network shows up there under
   Discovered; click Add and type the code. If it does not, use Add integration > Private Compute Network
   and type its address as well, for example `https://192.168.1.20:7443`.
3. Home Assistant shows a number with six digits. Type it where the invitation was made.

Discovery needs multicast between the hub and Home Assistant. It works with Home Assistant OS, and in a
container only on the host's network.

In scripts, `pcn invite --for home-assistant` skips the question what the device is for.

The dialog creates an ECDSA P-256 key and a certificate request and stores certificate, key and CA in the
config entry. The key never leaves Home Assistant, and the code is never sent: both sides prove that they
know it, over the CA that each of them sees. Somebody who answers in the hub's place therefore learns
nothing and gets no further.

Errors the dialog reports:

| Message | Cause |
|---|---|
| hub cannot be reached | wrong address or port, firewall, hub down |
| no hub answers at this address | another server at that address |
| the hub does not know this code | mistyped, used or expired; the invitation is from another hub |
| invitation is for another kind of device | choose Home Assistant when making it |
| too many wrong numbers | three wrong numbers end an invitation; make a new one |
| a device with this name is already in the network | choose another name, or `pcn remove homeassistant` |
| the hub certificate does not match the address | the hub has fixed addresses in `hub.yml` and this is none of them |
| this hub does not know invitations yet | update `pcn-hub` |
| already configured | this hub (identified by its CA) has an entry already |

Each hub can be added once. A second hub with its own CA becomes a second entry.

## Certificate

Client certificates are valid for 90 days. When fewer than 30 days remain, the integration renews
the certificate with the same key and stores the new one; a failed renewal is retried every hour. The
hub keeps the old certificate valid, so a lost answer does no harm. If the hub refuses the certificate
(`pcn remove homeassistant`, or the name was given to another device) or it has expired, Home Assistant
asks for a new code under Settings > Devices & services. Remove the old device first if it is still listed.

Certificate and key are stored in the config entry (`.storage/core.config_entries`) and are part of
Home Assistant backups. They are never written to the log or to entity attributes.

## Entities

One Home Assistant device per pcn device with the `agent` role, named `pcn <name>`, and one device
`pcn hub`. Entity IDs below use `pc` as the pcn device name and an English Home Assistant. Home
Assistant forms the IDs from the entity names in its language at the time the integration is added,
so a German one has `sensor.pcn_pc_zustand` for `sensor.pcn_pc_state`; the entity's page shows the ID.

| Entity | Content |
|---|---|
| `sensor.pcn_pc_state` | `offline`, `paused`, `blocked`, `running` or `idle`; the first that applies, in this order. Attributes: pause mode, block reason, running jobs, isolated, tags, last seen |
| `sensor.pcn_pc_current_job` | `project/job` of the first running job (`job 2/4` for a part), `none` when idle. Attributes: job ID, project, job, kind, attempt, started |
| `sensor.pcn_pc_cpu_load` | CPU load in %, unknown while offline |
| `binary_sensor.pcn_pc_blocked` | on while the device refuses work; attribute `reason` (e.g. `gaming`, `on battery`) |
| `switch.pcn_pc_pause` | on: finish the current job, then take no new one (`after-job`); off: take work again. Also on after "Pause now". Attributes: `mode`, and `extended_until` and `extended_by` while an exception lasts |
| `button.pcn_pc_pause_now` | pause at once; the hub hands running jobs to other devices |
| `button.pcn_pc_wake` | send Wake-on-LAN through the hub. Only for devices with a MAC address on the hub |
| `switch.pcn_pc_wake_automatically` | let the hub wake the device when queued work finishes clearly sooner there. Attributes: woken by hub, boot time, idle time before shutdown, last wake, `paused_until` while a pause lasts. Only for wakeable devices |
| `sensor.pcn_hub_queued_jobs` | jobs waiting |
| `sensor.pcn_hub_running_jobs` | jobs assigned or running |
| `sensor.pcn_hub_online_devices` | agents online; attributes list them |
| `binary_sensor.pcn_hub_reachable` | off while the hub does not answer; attribute: certificate expiry |
| `sensor.pcn_hub_unexpected_open_ports` | open ports from the last attack surface check that hub.yml does not expect ([surface.md](surface.md)); unknown before the first check. Attributes: checked, next check, checking, per target the open and unexpected ports per address and any error, enrolled devices, changes since the check before |
| `binary_sensor.pcn_hub_attack_surface` | on (problem) while a port is open that should not be, or a place could not be checked |
| `button.pcn_hub_check_open_ports` | start an attack surface check now; it takes a few minutes |

The action `pcn.pause_waking` keeps the hub from waking a device on its own for a while; the switch
stays on, and waking by hand works meanwhile. A duration of zero ends the pause. The hub keeps the
time, so it also holds while Home Assistant restarts, and one set with `pcn wake pc --pause` shows here.

```yaml
action: pcn.pause_waking
target:
  entity_id: switch.pcn_pc_wake_automatically
data:
  duration: {hours: 3}
```

The action `pcn.extend` lets a device compute until a time, or for a while, whatever pauses it meanwhile
([more](power.md#an-exception-for-once)). An automation that turns `switch.pcn_pc_pause` on every evening needs
no change: during an exception the switch shows that a pause was asked for, and it takes effect when the time
is up. A duration of zero ends the exception.

```yaml
action: pcn.extend
target:
  entity_id: switch.pcn_pc_pause
data:
  until: "02:00:00"
```

While the hub is unreachable every entity except `binary_sensor.pcn_hub_reachable` is unavailable.
A device that the hub no longer lists turns unavailable and can be deleted on its device page. New
agents appear on their own; so do the wake entities once the hub has a MAC address for a device.

Pause, wake and check controls are created only if the certificate carries the `observer` or
`client` role. The attack surface entities are unavailable with a hub that has no report yet.

## Events

| Event | When |
|---|---|
| `pcn_job_finished` | a job reached `succeeded` |
| `pcn_job_failed` | a job reached `failed`, `timed_out`, `cancelled` or `lost` |
| `pcn_surface_changed` | an attack surface check found a change: a port opened or closed, a place could not be checked or works again, a device was enrolled or removed |

Event data:

| Key | Content |
|---|---|
| `id` | job ID |
| `project` | project name |
| `job` | job name from `.pcn.yml` |
| `label` | job name with the part for split jobs, e.g. `api 2/4` |
| `device` | device that ran it, empty if it never left the queue |
| `state` | final state |
| `exit_code` | exit code of the command, `null` if it did not end on its own |
| `duration` | seconds from start to finish, `null` if it never started |
| `error` | the hub's error text, empty on success |

`pcn_surface_changed` carries `checked` (time of the check), `changes` (list of sentences such as
`vps IPv4: port 3001 now open (not expected)`), `message` (the same, one per line), `unexpected`
(number of unexpected open ports) and `failed` (places that could not be checked). The report that
is there when Home Assistant starts fires nothing.

Job events come from comparing polls: each job fires once, when it is first seen in a final state. Every
poll reads the 50 newest jobs and all queued and running ones; a job seen open that later shows up in
neither list is looked up on its own, so the parts of a large split job all report. Jobs that had
already ended when Home Assistant started do not fire. A job that ends while the hub is unreachable
fires once the hub answers again.

Push notification on failure, skipping jobs someone cancelled on purpose (replace `PHONE` with
the name of your mobile app notifier):

```yaml
alias: pcn job failed
triggers:
  - trigger: event
    event_type: pcn_job_failed
conditions:
  - condition: template
    value_template: "{{ trigger.event.data.state != 'cancelled' }}"
actions:
  - action: notify.mobile_app_PHONE
    data:
      title: "{{ trigger.event.data.project }}/{{ trigger.event.data.label }}: {{ trigger.event.data.state }}"
      message: >-
        {{ trigger.event.data.device or 'no device' }},
        exit code {{ trigger.event.data.exit_code if trigger.event.data.exit_code is not none else '-' }},
        {{ (trigger.event.data.duration or 0) | round(0) | int }} s.
        {{ trigger.event.data.error }}
mode: queued
```

Push notification for every change of the attack surface:

```yaml
alias: pcn attack surface changed
triggers:
  - trigger: event
    event_type: pcn_surface_changed
actions:
  - action: notify.mobile_app_PHONE
    data:
      title: >-
        {{ 'Unexpected open port' if trigger.event.data.unexpected else 'Attack surface changed' }}
      message: "{{ trigger.event.data.message }}"
      data:
        push:
          interruption-level: time-sensitive
mode: queued
```

## Dashboard

One card per device plus the hub. Replace `pc` with the device name; drop the two wake tiles for
devices that cannot be woken.

```yaml
type: vertical-stack
cards:
  - type: heading
    heading: pc
    heading_style: subtitle
  - type: grid
    columns: 2
    square: false
    cards:
      - type: tile
        entity: sensor.pcn_pc_state
        name: State
      - type: tile
        entity: sensor.pcn_pc_current_job
        name: Job
      - type: tile
        entity: sensor.pcn_pc_cpu_load
        name: CPU
      - type: tile
        entity: binary_sensor.pcn_pc_blocked
        name: Blocked
      - type: tile
        entity: switch.pcn_pc_pause
        name: Pause after job
      - type: tile
        entity: button.pcn_pc_pause_now
        name: Pause now
        icon_tap_action:
          action: perform-action
          perform_action: button.press
          target:
            entity_id: button.pcn_pc_pause_now
          confirmation:
            text: Pause pc now? Running jobs move to other devices.
      - type: tile
        entity: button.pcn_pc_wake
        name: Wake
        icon_tap_action:
          action: perform-action
          perform_action: button.press
          target:
            entity_id: button.pcn_pc_wake
      - type: tile
        entity: switch.pcn_pc_wake_automatically
        name: Wake automatically
  - type: entities
    title: Hub
    entities:
      - entity: binary_sensor.pcn_hub_reachable
        name: Reachable
      - entity: sensor.pcn_hub_queued_jobs
        name: Queued
      - entity: sensor.pcn_hub_running_jobs
        name: Running
      - entity: sensor.pcn_hub_online_devices
        name: Devices online
```

Attack surface: last check, open ports per place and what changed.

```yaml
type: vertical-stack
cards:
  - type: tile
    entity: binary_sensor.pcn_hub_attack_surface
    name: Attack surface
    features_position: bottom
  - type: markdown
    content: >-
      {% set s = states.sensor.pcn_hub_unexpected_open_ports %}
      {% if s and s.attributes.checked %}
      Checked {{ as_timestamp(s.attributes.checked) | timestamp_custom('%d.%m. %H:%M') }}{% if s.attributes.checking %}, checking now{% endif %}.
      {% for name, t in s.attributes.targets.items() %}

      **{{ name }}** (from {{ t.from }}, expected {{ t.expected | join(', ') or 'none' }})
      {% if t.error %}check failed: {{ t.error }}{% endif %}
      {% for ip, why in t.not_checked.items() %}
      - {{ ip }}: not checked, {{ why }}
      {% endfor %}
      {% for ip, ports in t.open.items() %}
      - {{ ip }}: {{ ports | join(', ') or 'none' }}{% if t.unexpected[ip] is defined %} **not expected: {{ t.unexpected[ip] | join(', ') }}**{% endif %}
      {% endfor %}
      {% endfor %}

      Devices: {{ s.attributes.devices | join(', ') }}
      {% if s.attributes.changes %}

      Changes: {{ s.attributes.changes | join('; ') }}
      {% endif %}
      {% else %}
      Not checked yet.
      {% endif %}
  - type: tile
    entity: button.pcn_hub_check_open_ports
    name: Check now
    icon_tap_action:
      action: perform-action
      perform_action: button.press
      target:
        entity_id: button.pcn_hub_check_open_ports
```

The state of the server's device (`sensor.pcn_vps_state` not `offline`) shows that the tunnel
between the hub and the server is up.

## Troubleshooting

More detail in the log:

```yaml
logger:
  logs:
    custom_components.pcn: debug
```

- Entities unavailable, `binary_sensor.pcn_hub_reachable` off: the hub does not answer. Check
  `pcn doctor` on another device and the hub's firewall for the Home Assistant address.
- Wake fails with "no MAC address": give the hub one from a client, `pcn wake pc --mac ...`.
- Removing the integration does not end its certificate; `pcn remove homeassistant` does.

## Tests

The HTTP, joining, renewal and event logic lives in modules without Home Assistant imports
(`api.py`, `join.py`, `pki.py`, `model.py`, `errors.py`) and is tested against a local TLS hub with a throwaway CA.
The tests in `tests/homeassistant/ha` run the integration inside Home Assistant and are skipped unless
`pytest-homeassistant-custom-component` is installed. `internal/join/testdata/join.json` holds values that the Go and the Python side must both compute. Use a
virtual environment outside the repository:

```sh
python3.14 -m venv /tmp/pcn-ha-venv
/tmp/pcn-ha-venv/bin/pip install pytest pytest-asyncio aiohttp cryptography
/tmp/pcn-ha-venv/bin/pip install pytest-homeassistant-custom-component   # optional, large
/tmp/pcn-ha-venv/bin/pip install "$(grep -h '^habluetooth==' /tmp/pcn-ha-venv/lib/python3*/site-packages/homeassistant/package_constraints.txt)"
/tmp/pcn-ha-venv/bin/python -m pytest -p no:cacheprovider tests/homeassistant
```
