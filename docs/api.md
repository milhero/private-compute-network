# API v1

HTTPS with mutual TLS on the hub (default port 7443). All bodies are JSON; types are defined in [`api/types.go`](../api/types.go). Every route except `POST /v1/enroll` requires a client certificate issued by the hub CA. Roles come from the certificate (`agent`, `client`, `observer`, `submit`). Errors return a non-2xx status with `APIError {code, message}`.

Sizes are integers in bytes, durations are Go duration strings (`"30m0s"`), times are RFC 3339.

## Enrollment

| Method | Path | Role | Body | Response |
|---|---|---|---|---|
| POST | `/v1/enroll` | none | `EnrollRequest` | `EnrollResponse` |
| POST | `/v1/renew` | any | `RenewRequest` | `EnrollResponse` |

A one-time code (created on the hub with `pcn-hub code`) is valid for a short time and a single use. The device generates its key locally and sends a CSR; the key never leaves the device.

## Read

| Method | Path | Role | Response |
|---|---|---|---|
| GET | `/v1/health` | any | `Health` |
| GET | `/v1/devices` | any | `[]Device` |
| GET | `/v1/jobs?state=&project=&limit=` | any | `[]Job` (newest first); a queued job carries `waiting`, the reason it has no device yet, and every job that has not finished carries `estimates`, one `DeviceEstimate` per device as in `/v1/estimate`, best first |
| GET | `/v1/jobs/{id}` | any | `Job`, with `waiting` and `estimates` as above |
| GET | `/v1/jobs/{id}/logs?offset=&follow=1` | client, own jobs | `text/plain`, streamed while the job runs when `follow=1` |
| GET | `/v1/jobs/{id}/attestation` | client, submit for its jobs | `Attestation`, the hub's signature over the job's result ([signing.md](signing.md)) |
| GET | `/v1/blobs/{sha256}` | client; agent for its leases; submit for its jobs | raw bytes |
| GET | `/v1/toolboxes` | any | `[]ToolboxRef` (current versions) |
| GET | `/v1/audit?limit=` | client | `[]AuditEntry` |
| GET | `/v1/surface` | client, observer | `SurfaceReport`, the last attack surface check ([surface.md](surface.md)) |
| GET | `/v1/events` | any | `text/event-stream` of `Event` (`device.updated`, `job.updated`, `surface.updated`) |

Clients see every job. Observers see every job without its command, environment and log. Agents and
submitters without the client role see only jobs they submitted or that run on them.

## Control

| Method | Path | Role | Body | Response |
|---|---|---|---|---|
| PUT | `/v1/blobs/{sha256}` | client, agent, submit | raw bytes | `201` |
| POST | `/v1/jobs` | client, submit | `SubmitRequest` | `Job` |
| POST | `/v1/jobs/{id}/cancel` | client, submit (own jobs) | none | `Job` |
| POST | `/v1/jobs/report-local` | client, submit | `LocalReport` | `Job` |
| POST | `/v1/estimate` | client, observer, submit | `EstimateRequest` | `Estimate`: per device the expected finish, its range, confidence and basis, or why the device is left out. Submits nothing. |
| POST | `/v1/devices/{name}/pause` | client, observer | `PauseRequest` | `Device` |
| POST | `/v1/devices/{name}/wake` | client, observer | none | `Device`; sends Wake-on-LAN unless the device is online. `409 not_wakeable` without a MAC address |
| PUT | `/v1/devices/{name}/wake` | client; observer only `auto` | `WakeSettings` | `Device` |
| PUT | `/v1/secrets/{project}/{name}` | client | raw value | `204` |
| PUT | `/v1/toolboxes/{name}/{version}/{arch}` | client | `{"blob": sha256}` | `ToolboxRef` |
| POST | `/v1/surface/check` | client, observer | none | `202` with the current `SurfaceReport`; `409` without targets in hub.yml |

## Agent

| Method | Path | Body | Response |
|---|---|---|---|
| POST | `/v1/agent/heartbeat` | `Heartbeat` | `HeartbeatResponse` |
| POST | `/v1/agent/lease` | none | `Lease` or `204` after up to 25 s |
| POST | `/v1/jobs/{id}/start` | `{"lease_gen": n}` | `204` |
| POST | `/v1/jobs/{id}/logs?seq=&lease_gen=` | raw chunk | `204` (idempotent per `seq`) |
| POST | `/v1/jobs/{id}/finish` | `FinishReport` | `204`, `409 stale_lease` when the lease was taken away |
| POST | `/v1/surface/probes/{id}` | `ProbeResult` | `204`; the answer to a `probe` from the heartbeat response, `404` when nobody waits for it |

An agent may only act on jobs leased to it. Every lease carries a generation; a requeued job gets a new one, so a late result of an earlier attempt is rejected.

## Timing

- Agents send a heartbeat every 10 s. A device without heartbeat for 30 s is offline; its jobs are requeued after 45 s, at most 3 attempts, then `lost`.
- An assigned job not started within 30 s goes back to the queue.
- A heartbeat carries `in_use` while someone is signed in at the device; its answer carries `shutdown` when the hub woke the device and it sat idle (see [power.md](power.md)).

## Local API (desktop apps)

Desktop apps never hold certificates. The local `pcn-agent` serves a small API on the loopback interface and forwards to the hub with its own certificate (the agent of a device with a desktop app needs `observer` or `client` next to `agent`; with `agent` alone the app sees only that device's own jobs and cannot pause or wake, and the agent says so in its log).

- Address and token are in `<config>/local-api.json` (mode 0600): `{"url": "http://127.0.0.1:7444", "token": "<random>"}`. `<config>` is the `config` folder of the device folder (macOS: `~/Library/Application Support/Private Compute Network/config`).
- Every request carries `Authorization: Bearer <token>`.

| Method | Path | Response |
|---|---|---|
| GET | `/v1/local/status` | `LocalStatus` |
| GET | `/v1/devices` | `[]Device` (forwarded) |
| GET | `/v1/jobs?state=&limit=` | `[]Job` (forwarded) |
| GET | `/v1/jobs/{id}/logs?offset=&follow=1` | text (forwarded) |
| GET | `/v1/events` | SSE (forwarded) |
| POST | `/v1/devices/{name}/pause` | `Device` (forwarded) |
| POST | `/v1/devices/{name}/wake` | `Device` (forwarded) |
| POST | `/v1/jobs/{id}/cancel` | `Job` (forwarded) |
| POST | `/v1/local/presence` | `204`; body `{"fullscreen": bool, "idle": "90s"}`, the desktop app's view of the signed-in session, valid for a minute (see [power.md](power.md)) |

`LocalStatus`: `{"device": string, "agent_version": string, "hub_reachable": bool, "paused": PauseMode, "blocked": string, "power": "ac" | "battery" | "", "running": [Job], "cache_used": int, "cache_limit": int}`.

When the hub is unreachable, forwarded routes return `502` with `APIError{code: "hub_unreachable"}` and `/v1/local/status` still answers.
