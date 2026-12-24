# API v1

HTTPS with mutual TLS on the hub (default port 7443). All bodies are JSON; types are defined in [`api/types.go`](../api/types.go). Every route except `POST /v1/enroll` and `POST /v1/join` requires a client certificate issued by the hub CA. Roles (`agent`, `client`, `observer`, `operator`, `submit`, `admin`) count when both the certificate and the hub's device list have them: a role taken away ends at once, open streams included, and a new one comes with the next renewal. Errors return a non-2xx status with `APIError {code, message, fields}`; `fields` names what is wrong with each field of a request, by its path such as `limits.cpus`.

The hub's certificate names its fixed addresses from `hub.yml` and, with discovery, `pcn-` with the first eight hex digits of the CA's fingerprint and `.local`. A client that reached the hub at another address accepts that name as well; the certificate has to come from its CA in any case.

Sizes are integers in bytes, durations are Go duration strings (`"30m0s"`), times are RFC 3339.

## Enrollment

| Method | Path | Role | Body | Response |
|---|---|---|---|---|
| POST | `/v1/enroll` | none | `EnrollRequest` | `EnrollResponse` |
| POST | `/v1/renew` | any | `RenewRequest` | `EnrollResponse` |

A one-time code (created on the hub with `pcn-hub code`) is valid for a short time and a single use. The device generates its key locally and sends a CSR; the key never leaves the device.

### Invitations

| Method | Path | Role | Body | Response |
|---|---|---|---|---|
| POST | `/v1/invitations` | admin | `InvitationRequest` | `201`, `Invitation` with `code`, which no later answer contains |
| GET | `/v1/invitations` | admin | | `[]Invitation` that have not expired |
| GET | `/v1/invitations/{id}` | admin | | `Invitation`: `state` is `open`, `answered` (with `device` and `system`), `confirmed` or `refused` |
| POST | `/v1/invitations/{id}/confirm` | admin | `ConfirmRequest` with the number the device shows | `Invitation`; `409` `wrong_number` uses up one of three tries |
| DELETE | `/v1/invitations/{id}` | admin | | `204` |
| DELETE | `/v1/devices/{name}` | admin | | `204`; its certificates end at once. A device cannot remove itself |
| POST | `/v1/join` | none | `JoinRequest` | `JoinResponse` |

A code has 80 random bits in 16 characters (`A-Z`, `2-7`). Both sides derive from it, with SHA-256, an
`id`, which names the invitation and may be seen, and a key, which never leaves them. A new device
connects to the hub, notes the fingerprint of the CA it presents and sends `proof`, an HMAC with the
key over that fingerprint and its request. The hub checks it against its own CA and answers with its
own `proof`. A server in between has another CA, so neither side accepts the other through it. Details
are in [`internal/join`](../internal/join/join.go).

The number protects against somebody who has seen the code. It is another HMAC, over the CA, the
device's CSR and a random `nonce` from each side. The device first sends only a `commitment` to its
nonce, the hub answers with its own, and then the device reveals: neither side can try keys or nonces
until a certain number comes out. From then on the device repeats its request every two seconds. Once
somebody has confirmed the number, the answer has `state` `confirmed` and carries the certificate as
in `EnrollResponse`, for five minutes or until the device is removed. The first device that proves the
code takes the invitation.
`409` with `name_taken` or `wrong_program` (an invitation to run jobs answered by `pcn`, or the
reverse) leaves it open.

## Read

| Method | Path | Role | Response |
|---|---|---|---|
| GET | `/v1/health` | any | `Health` |
| GET | `/v1/devices` | any | `[]Device` |
| GET | `/v1/jobs?state=&project=&name=&device=&since=&until=&before=&limit=` | any | `[]Job` (newest first); a queued job carries `waiting`, the reason it has no device yet, with `waiting_reason` as a code, and every job that has not finished carries `estimates`, one `DeviceEstimate` per device as in `/v1/estimate`, best first. `since` and `until` (RFC 3339) keep jobs created in `[since, until)`; `before` names the last job of the previous page and continues after it, `400` when no such job exists. A job that has had a device also carries `comparison`, the estimates of that moment for every device, also once it finished |
| GET | `/v1/jobs/{id}` | any | `Job`, with `waiting`, `estimates` and `comparison` as above |
| GET | `/v1/jobs/{id}/logs?offset=&follow=1` | client, operator, own jobs | `text/plain`, streamed while the job runs when `follow=1` |
| GET | `/v1/jobs/{id}/attestation` | client, submit for its jobs | `Attestation`, the hub's signature over the job's result ([signing.md](signing.md)) |
| GET | `/v1/blobs/{sha256}` | client; agent for its leases; submit for its jobs | raw bytes |
| GET | `/v1/toolboxes` | any | `[]ToolboxRef` (current versions) |
| GET | `/v1/audit?limit=` | client | `[]AuditEntry` |
| GET | `/v1/surface` | client, observer, operator | `SurfaceReport`, the last attack surface check ([surface.md](surface.md)) |
| GET | `/v1/stats?from=&to=&bucket=&tz=&group=` | client, observer, operator | `Stats`: finished jobs per hour or day and per device or project, with totals and the time saved against the devices tagged `stats.baseline_tag` (see below) |
| GET | `/v1/load?minutes=` | client, observer, operator | `LoadHistory`: per device the mean CPU load of each minute and that of its busiest part (CPU or GPU), 1 to 60 minutes (default 60), from the hub's memory; a minute without heartbeats has no point |
| GET | `/v1/devices/{name}/measurements?hours=&values=` | client, observer, operator | `DeviceMeasurements`: what the device measured over the last hours (1 to 17520, default 24), by the minute up to 48 hours and by the hour beyond. `values` names the ones wanted in `points`, separated by commas (default all). `now` holds the last values by name, `points` is `[{"at": time, "values": {name: [samples, mean, highest]}}]`, `slowdown`, `influences` and `runs` are what the hub learned from past runs |
| GET | `/v1/events` | any | `text/event-stream` of `Event` (`device.updated`, `job.updated`, `surface.updated`) |

Clients and operators see every job. Observers see every job without its command, environment and log. Agents and
submitters without those roles see only jobs they submitted or that run on them.

`operator` is the role for a computer with the desktop app: everything an observer may, plus every
job in full with its log, and cancelling any job. It may not submit jobs or change secrets,
toolboxes or the network. Join such a computer with `--roles agent,operator`, or give an enrolled
one the role on the hub with `pcn-hub grant <device> operator`; the agent renews its certificate
with the next heartbeat.

### Statistics

`/v1/stats` defaults to the seven days up to now, `bucket=day`, `tz=UTC`, `group=device`. `from`
and `to` are RFC 3339 times, `tz` an IANA zone such as `Europe/Berlin`. Buckets start at local
midnight or the local full hour and cover the whole range, empty ones included; a day with a
daylight saving change has 23 or 25 hours. Hourly ranges cover at most 31 days, daily ones 366.

A job counts in the bucket of its finish time. `compute` sums the run phase (`timings.run`) of all
counted jobs, `median_run` is the median over succeeded jobs, `failed` counts failed, timed out
and lost jobs. Jobs cancelled before any device took them are left out.

`saved` sums, over succeeded jobs, how much shorter they ran than expected on the fastest device
with the baseline tag. The hub stores that expectation per job when it assigns the job elsewhere,
from the job's history and the devices' benchmark; it ignores whether that device was up, busy or
paused, and the job's `pinned` and `avoid_tags`. `saved.time` is negative when jobs ran slower.
A job counts no saved time when no device with the tag has a run time from
earlier runs to go by, its own or converted by benchmark, since a default for the kind of job
would only be a guess. `saved` is missing when no device has the tag.

### What a job uses

A device's `load.jobs` says per running job, by its ID, what its containers use right now:
`{"cpus": 2.8, "memory": 3328599654, "cpu_limit": 6, "memory_limit": 8589934592}`, in cores and bytes,
services included. It comes with the heartbeat; agents before this field send none.

A job that has not finished also carries `uses` once earlier runs were measured: `{"cpus": 1.7, "memory":
2684354560, "asks_cpus": 4, "asks_memory": 8589934592}`, what the hub plans with next to what the job asks for,
services included; a value that is 0 or missing is still planned as asked for. A running one carries `ends`, when it
will likely be done, and `ends_late`, when at the latest in nine of ten cases; both go by the earlier runs that
took at least as long as this one already does. A waiting one names in `waiting_device` the device its
`waiting_reason` is about, empty when the reason holds for all. A device without room says in `busy_until` when
it will likely take another job, and in `lacks_toolboxes` which toolboxes jobs lately could not get there.

Job events carry none of these, nor estimates: keep the last known ones until the next list.

### Why a run takes as long as it does

A `DeviceEstimate` has `run`, how long the job would take if it started there, and `usual`, how long it takes there
when nothing else goes on. `factors` lists what makes the difference, each with `code`, `args` and `extra`, the
time it adds; `extra` is negative when it makes the run shorter:

- `other_programs` (`percent`): programs that are not pcn's keep the processor busy
- `jobs_beside` (`jobs`): that many pcn jobs run beside it
- `condition` (`sensor`): the state of the device, by the sensor that says the most

`cpus` and `memory` are only there when the job would get less than it asks for.

A job's `comparison` holds one `DeviceEstimate` per device as the hub saw it when it assigned the
job. `run` is the time the command itself would take there, also for a device that was left out, as
long as earlier runs give one; `basis_code` `no_history` marks a default that says nothing.

### Reason codes

Each text field that says why comes with a code for the apps: `blocked_reason` next to `blocked`
on devices, `waiting_reason` next to `waiting` on jobs, and `reason_code` and `basis_code` next to
`reason` and `basis` in estimates. A code is `{code, args}`; the text fields keep their wording.

- Device blocked: `gaming`, `process` (`name`), `gpu_busy` (`percent`), `cpu_busy` (`percent`, from the hub: other programs keep the processor busy), `disk_low` (`free`, `need`), `runtime_down` (`runtime`), `in_use`, `on_battery` (it still gets jobs that name it), `other` (`text`, from an agent without codes).
- Job waiting or device left out: `pinned_elsewhere`, `wrong_project`, `avoided`, `offline`, `paused`, `shutting_down`, `arch`, `vps_only`, `away_from_home`, `not_isolated`, `no_gpu`, `busy`, `too_few_cpus` (only from older hubs), `too_little_memory`, `too_slow` (it would likely run into its time limit there, and another device makes it), `no_toolbox` (`toolbox`: a job lately could not get it there), `agent_outdated` (the job needs a feature the device's agent lacks), `no_device`, `held` (`device`, `instead`: the second is free, but the job waits for the first, which still finishes it sooner), `waking` (`device`), and the device codes above.
- Estimate basis: `runs_here` (`runs`), `runs_elsewhere` (`runs`), `no_history` (`kind`), each with `busy_percent` when the run time was stretched for the device's load. `passed` is `"0"` when none of the runs succeeded.

## Control

| Method | Path | Role | Body | Response |
|---|---|---|---|---|
| PUT | `/v1/blobs/{sha256}` | client, agent, submit | raw bytes | `201` |
| POST | `/v1/jobs` | client, submit | `SubmitRequest` | `Job`; `passed` names an earlier run that succeeded with the same files and job. A job that allows `reuse` may come back finished, with the job whose result it took in `reused` and no device; `fresh` prevents that |
| POST | `/v1/jobs/{id}/cancel` | client, operator, submit (own jobs) | none | `Job` |
| POST | `/v1/jobs/report-local` | client, submit | `LocalReport` | `Job` |
| POST | `/v1/estimate` | client, observer, operator, submit | `EstimateRequest` | `Estimate`: per device the expected finish, its range, confidence and basis, or why the device is left out. Submits nothing. |
| POST | `/v1/devices/{name}/pause` | client, observer, operator | `PauseRequest` | `Device` |
| POST | `/v1/devices/{name}/wake` | client, observer, operator | none | `Device`; sends Wake-on-LAN unless the device is online. `409 not_wakeable` without a MAC address |
| PUT | `/v1/devices/{name}/wake` | client; observer and operator only `auto` and `pause_for` | `WakeSettings`; `pause_for` suspends automatic waking for that long (`"2h0m0s"`, at most 31 days), `"0s"` ends the pause | `Device`; `wake.paused_until` is set while a pause lasts |
| PUT | `/v1/devices/{name}/extension` | client, observer, operator | `{"until": time}`, at most 24 hours from now | `Device`; until then it takes jobs whatever pauses it meanwhile ([power.md](power.md#an-exception-for-once)). `extension` holds `until`, `by` (the device it came from) and `then`, the pause that takes effect afterwards; `paused` stays what holds right now. Pausing with `now` ends it |
| DELETE | `/v1/devices/{name}/extension` | client, observer, operator | none | `Device`; a pause that waited takes effect at once |
| PUT | `/v1/jobs/{id}/placement` | client, operator | `Placement`: `device`, `force` (start there although the device is paused, in use, on battery or full; needs `device`) and `first` (before every other waiting job, its device takes nothing else meanwhile). It replaces what was decided before; `{}` leaves the job to the hub, also one submitted for a device | `Job` with its `placement` and `by`, the device it came from. `409 conflict` unless the job waits, `409 not_possible` with a `reason` when it cannot run there; an estimate's `can_force` says where force would start it |
| PUT | `/v1/devices/{name}/appearance` | client, observer, operator | `{"color": "teal"}` | `Device`; `color` is one of `blue`, `purple`, `teal`, `green`, `orange`, `pink`, `indigo`, `yellow`. New devices that run jobs get the first color no device has, then the least used |
| PUT | `/v1/secrets/{project}/{name}` | client | raw value | `204` |
| PUT | `/v1/toolboxes/{name}/{version}/{arch}` | client | `{"blob": sha256}` | `ToolboxRef` |
| POST | `/v1/surface/check` | client, observer, operator | none | `202` with the current `SurfaceReport`; `409` without targets in hub.yml |

## Agent

| Method | Path | Body | Response |
|---|---|---|---|
| POST | `/v1/agent/heartbeat` | `Heartbeat` | `HeartbeatResponse` |
| POST | `/v1/agent/lease` | none | `Lease` or `204` after up to 25 s |
| POST | `/v1/jobs/{id}/start` | `{"lease_gen": n}` | `204` |
| POST | `/v1/jobs/{id}/logs?seq=&lease_gen=` | raw chunk | `204` (idempotent per `seq`) |
| POST | `/v1/jobs/{id}/finish` | `FinishReport`; `no_toolbox` says that the job never started because the device cannot get its toolbox, then the hub gives it to another one | `204`, `409 stale_lease` when the lease was taken away |
| POST | `/v1/surface/probes/{id}` | `ProbeResult` | `204`; the answer to a `probe` from the heartbeat response, `404` when nobody waits for it |

An agent may only act on jobs leased to it. Every lease carries a generation; a requeued job gets a new one, so a late result of an earlier attempt is rejected.

## Timing

- Agents send a heartbeat every 10 s. A device without heartbeat for 30 s is offline; its jobs are requeued after 45 s, at most 3 attempts, then `lost`.
- An assigned job not started within 30 s goes back to the queue.
- A heartbeat carries `in_use` while someone is signed in at the device; its answer carries `shutdown` when the hub woke the device and it sat idle (see [power.md](power.md)), and `renew` when the hub granted a role the device's certificate lacks; the agent then renews at once.

## Local API (desktop apps)

Desktop apps never hold certificates. The local `pcn-agent` serves a small API on the loopback interface and forwards to the hub with its own certificate (the agent of a device with a desktop app needs `operator` next to `agent`; with `agent` alone the app sees only that device's own jobs and cannot pause or wake, and the agent says so in its log).

- Address and token are in `<config>/local-api.json` (mode 0600): `{"url": "http://127.0.0.1:7444", "token": "<random>"}`. `<config>` is the `config` folder of the device folder (macOS: `~/Library/Application Support/Private Compute Network/config`). The file stays when the agent ends: without it the device has not been set up, with it and no answer the agent is not running.
- Every request carries `Authorization: Bearer <token>`, except the one for the device's name.

| Method | Path | Response |
|---|---|---|
| GET | `/v1/local/name` | `{"device": string}`, without a token: `pcn` run by another user of the machine asks it which device this is |
| GET | `/v1/local/status` | `LocalStatus` |
| GET | `/v1/local/settings` | `LocalSettings`: `while_active`, the `modes` this device supports, `limits` (`cpus`, `memory`, `gpu`), `cache_limit` and the `hardware` that bounds them |
| PUT | `/v1/local/settings` | `LocalSettings`; body `LocalSettingsUpdate`, every field optional. All or nothing: a field out of bounds changes nothing and answers `400` with a message per field in `fields`. Bounds: CPUs 1 to the cores, memory 1 GiB to the memory minus 2 GiB, cache at least 2 GiB, GPU only when one is found. Saved to `agent.local.yml`; limits reach the hub with the next heartbeat and apply to the next job |
| POST | `/v1/local/cache/clear` | `{"freed": bytes}`; also deletes the images the agent fetched; `409 busy` while a job runs |
| GET | `/v1/devices` | `[]Device` (forwarded) |
| GET | `/v1/jobs?state=&project=&name=&device=&since=&until=&before=&limit=` | `[]Job` (forwarded) |
| GET | `/v1/jobs/{id}` | `Job` (forwarded) |
| GET | `/v1/jobs/{id}/logs?offset=&follow=1` | text (forwarded) |
| GET | `/v1/events` | SSE (forwarded) |
| GET | `/v1/stats?…` | `Stats` (forwarded) |
| GET | `/v1/load?minutes=` | `LoadHistory` (forwarded) |
| GET | `/v1/devices/{name}/measurements?hours=&values=` | `DeviceMeasurements` (forwarded) |
| POST | `/v1/devices/{name}/pause` | `Device` (forwarded) |
| POST | `/v1/devices/{name}/wake` | `Device` (forwarded) |
| PUT | `/v1/devices/{name}/wake` | `Device` (forwarded) |
| PUT, DELETE | `/v1/devices/{name}/extension` | `Device` (forwarded) |
| PUT | `/v1/jobs/{id}/placement` | `Job` (forwarded) |
| PUT | `/v1/devices/{name}/appearance` | `Device` (forwarded) |
| POST | `/v1/jobs/{id}/cancel` | `Job` (forwarded) |
| POST, GET, DELETE | `/v1/invitations…` | as on the hub (forwarded); the device needs `admin` |
| DELETE | `/v1/devices/{name}` | `204` (forwarded); the device needs `admin` |
| POST | `/v1/local/presence` | `204`; body `{"fullscreen": bool, "idle": "90s", "host_cpu_percent": 12.5}`, the desktop app's view of the signed-in session, valid for a minute (see [power.md](power.md)). `host_mem_free` and `host_mem_total` (bytes, optional) are the memory of all of Windows, which the hub reads as `load.host_mem_free` when it decides on another job; the sensor `mem_cached`, file cache inside WSL that a job can have at once, counts as free there. `host_cpu_percent` is optional: the Windows app sends the load of all of Windows, which the agent inside WSL reports instead of its own while the report is fresh |

`LocalStatus`: `{"device": string, "agent_version": string, "hub": string, "hub_reachable": bool, "connected_since": time, "paused": PauseMode, "blocked": string, "blocked_reason": Reason, "power": "ac" | "battery" | "", "running": [Job], "cache_used": int, "cache_limit": int}`. `connected_since` is when the hub last became reachable and is missing while it is not.

When the hub is unreachable, forwarded routes return `502` with `APIError{code: "hub_unreachable"}` and `/v1/local/status` still answers.
