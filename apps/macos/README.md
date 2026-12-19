# Private Compute Network for macOS

A small menu bar app that shows what your compute network is doing and lets you
control this Mac's part in it.

![The menu bar window with demo data](docs/screenshot.png)

## What it does

- **Menu bar icon**: a monochrome symbol that shows this Mac's state: idle,
  computing, paused, not taking jobs (for example on battery), hub unreachable,
  or agent not running.
- **Window**:
  - **Header**: the state of the network as seen from this Mac.
  - **Devices**: every device, with a status dot, CPU load and current job.
  - **Running jobs**: time elapsed against the job's time limit. There is a
    slot for "time remaining", which fills in once the hub sends forecasts.
  - **Queue**: jobs waiting for a device.
  - **Pause this Mac**: pause now, or after the current job.
  - **Wake PC**: wakes a sleeping PC. When the agent does not offer this yet,
    the button is disabled and says why.
  - **Settings**: notifications when a job finishes or fails, Open at login, and
    which PC to wake if there are several.
  - **Quit**.
- **Live updates**: the app follows the agent's event stream and reconnects
  with increasing delays when the stream drops. As a fallback it also asks for
  status, devices and jobs every 5 seconds.
- **Quiet failures**: a missing setup, a stopped agent or an unreachable hub
  each show a calm message in the window. The app keeps trying in the
  background and recovers by itself.
- **Languages**: English and German. The system language decides.

## Requirements

- macOS 26 or later.
- Xcode 26 or later. The command line tools alone are not enough, because the
  build needs `xcstringstool` and the macOS 26 SDK.

There are no third-party dependencies.

## Build and run

```sh
cd apps/macos
./build.sh                  # builds "build/Private Compute Network.app"
./build.sh --open           # builds and starts it
./build.sh --open --mock    # builds and starts it with simulated data
```

`build.sh` does the following:

1. Compiles in release mode.
2. Assembles the `.app` bundle: an `Info.plist` with `LSUIElement`, so there is
   no Dock icon; the compiled strings; and the icon.
3. Signs the bundle ad hoc (`codesign --sign -`). No developer account or
   notarisation is needed to run it on your own Mac.

It reads these settings from the environment:

| Variable | Default |
|---|---|
| `BUNDLE_ID` | `local.pcn.menubar` |
| `APP_NAME` | `Private Compute Network` |
| `VERSION` | `0.1.0` |
| `OUT` | `apps/macos/build` |

Example: `BUNDLE_ID=com.example.pcn ./build.sh`.

To keep the app, drag it from `build/` into `/Applications` before you turn on
"Open at login". Login items point to the app where it was when you turned
them on.

### Tests

```sh
swift build
swift test
```

The tests cover:

- decoding of every API type, including Go durations, Go `null` lists and
  RFC 3339 times;
- the event stream parser;
- how the menu bar state is derived;
- notification decisions;
- the local API client;
- the app model, against a fake backend;
- the mock network.

`swift run PCNMenuBar` also works for a quick look. Without the app bundle,
though, the app shows English only, and notifications and Open at login are
unavailable.

## Demo data

Start the app with `--mock`, or set `PCN_MOCK=1`, to use a simulated network
instead of the real agent. The simulation has three devices: a VPS, a Windows
PC that goes to sleep and can be woken, and this Mac. Jobs arrive, run, finish
and sometimes fail.

The `Demo data` badge in the window shows that it is not real.

To check other situations, pass `--mock-scenario=<name>` or set
`PCN_MOCK_SCENARIO=<name>`:

| Scenario | What it shows |
|---|---|
| `normal` | everything works (the default) |
| `battery` | this Mac is on battery and takes no jobs |
| `paused` | this Mac is paused |
| `hub-down` | the agent runs but cannot reach the hub |
| `agent-down` | the agent is not running |
| `not-configured` | this Mac has not been set up yet |
| `wake-unavailable` | the agent does not offer the wake route yet |

```sh
open "build/Private Compute Network.app" --args --mock-scenario=hub-down
```

The `--preview-window` argument is a development aid. It shows the same content
in a floating panel that stays open, so the design can be checked or captured
with `screencapture -l` without clicking the menu bar.

## How it finds the local API

The app never talks to the hub and never handles certificates. It only talks to
the local `pcn-agent` on this Mac, as described in "Local API (desktop apps)" in
[`docs/api.md`](../../docs/api.md):

1. It reads `~/Library/Application Support/Private Compute Network/config/local-api.json`,
   which the agent writes: `{"url": "http://127.0.0.1:7444", "token": "…"}`.
   For testing, `PCN_LOCAL_API_CONFIG=/path/to/local-api.json` points it at
   another file.
2. Every request sends `Authorization: Bearer <token>`. The file is read again
   for each request, so a new token or port is picked up without a restart.
3. It uses these routes:
   - `GET /v1/local/status`, `GET /v1/devices`, `GET /v1/jobs?limit=100`
   - `GET /v1/events` (server-sent events)
   - `POST /v1/devices/{name}/pause`
   - `POST /v1/devices/{name}/wake`

How it reacts when something is missing:

| Situation | What the window shows |
|---|---|
| No `local-api.json` | "Not set up" |
| Agent not answering | "Agent not running" |
| Token refused | "Access denied" |
| `/v1/local/status` reports `hub_reachable: false`, or a forwarded route answers `502 hub_unreachable` | "Hub unreachable", with the last known state dimmed |
| Wake route answers 404, 405 or 501 | the Wake button is disabled with a short hint |

## Layout

| Path | Contents |
|---|---|
| `Sources/PCNKit/Models` | API types and tolerant decoding (Go durations, byte sizes, RFC 3339 times) |
| `Sources/PCNKit/LocalAPI` | config file, HTTP client, event stream parser, errors |
| `Sources/PCNKit/State` | the app model (`NetworkModel`), menu bar state, reconnect delays, notification decisions |
| `Sources/PCNKit/Mock` | the simulated network for `--mock` |
| `Sources/PCNMenuBar` | the SwiftUI app: menu bar scene, notifications, login item |
| `Sources/PCNMenuBar/Views` | the window's sections and shared components |
| `Resources` | String Catalog, app icon and the script that draws the icon |
| `Tests/PCNKitTests` | unit tests |

## Translations

Every text the app shows is a key in `Resources/Localizable.xcstrings`, with English and
German. The keys have the same names as in the Windows app; where its words name the PC,
the Mac's name the Mac. The app reads the catalog itself, so the language chosen in its
settings applies at once, without a restart.

To add a text, add its key with both languages to the catalog (in Xcode or by hand), then run:

```sh
./strings.sh
```

It writes `Sources/PCNKit/Display/TextKey.swift` from the catalog and lists keys without
German, keys whose languages use different placeholders, and keys of the Windows app that
the catalog lacks. Placeholders are `{0}`, `{1}` or named ones such as `{percent}`.

Reasons the hub sends as codes ("process", "disk_low") have a text under `Code_<code>`;
reasons a device reports in plain English ("gaming", "on battery") are translated in
`Texts.reason`. A code the app does not know shows the hub's own text.

## Icon

`Resources/AppIcon.icns` and the menu bar images in `Resources/MenuBar` are rendered from the
logo templates in [apps/design](../design/README.md), together with the Windows icons. From the
repository root:

```sh
swift apps/design/make-icons.swift
```
