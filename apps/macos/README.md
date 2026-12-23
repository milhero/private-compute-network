# Private Compute Network for macOS

A Mac app for your compute network: a window with an overview, the jobs, their
history and your projects; a settings window; and a compact view in the menu bar.

![The window with demo data](docs/screenshot.png)

## What it does

- **Window** (from "Open window" in the menu bar, or by opening the app again in
  Finder, Spotlight or the Dock):
  - **Sidebar**: the pages, every device with its state, the load of its busiest
    part (CPU or GPU) and its curve; a click opens the device, a right click pauses,
    resumes or wakes it, and the connection to the hub.
  - **Overview**: running and next jobs, the week's figures with time saved, a
    chart of computing time, a timeline of the last hours and the latest results.
  - **Jobs**: what runs, what waits and why, with estimates per device. Each job
    opens its live log beside the list and can be cancelled. "Details", closed at
    first, shows what a running job uses and how long it would take on each
    device; for a finished job it is above the log.
  - **History**: finished jobs with filters for time, project, device and outcome,
    in numbered pages, each with its log, which a button copies.
  - **Projects**: per project the runs, the share that passed, run times per
    device and the time saved.
  - **Statistics**: how much the devices were used today, in the last 3, 7 or 30
    days or ever: jobs, compute time, the share that passed and the time saved,
    over time, per device (unused ones too) and per project. A click on a device
    or project shows its runs in the history.
  - **Device**: one device: its load, memory and temperatures now and over the last
    hour, day or week, what the hub found to slow jobs on it, what jobs may use, and
    its last jobs; with buttons to pause, resume or wake it.
  - ⌘1 to ⌘5 open the pages, ⌘R loads the open one again.
- **Settings window** (⌘, or "Settings…" in the menu bar), with the usual tabs:
  - **General**: language, formats, open at login, menu bar icon, Dock icon.
  - **Appearance**: light, dark or as macOS; accent color; text size; device
    colors, which apply on every device.
  - **This Mac**: compute for the network (pause now or after the job), what runs
    while you use the Mac, CPU, memory and GPU limits, the cache limit and Clear.
    These go to the agent when a control is let go; when the agent refuses a
    value, the control goes back and its reason shows below it.
  - **Notifications**: when a job fails, when it is done.
  - **Network**: the hub, the devices with role, version and last seen, which
    device to wake and whether the hub wakes it by itself. Add a device shows the
    command for the new one and asks for the number it shows; Remove a device
    takes one out. Both need the role `admin`.
  - **About**: versions, the agent's log, the documentation.
- **Menu bar**: a monochrome icon with this Mac's state (idle, computing, paused,
  not taking jobs, hub unreachable, agent not running) and a compact view: the
  devices with their busiest part (CPU or GPU), running and waiting jobs, pause and wake, Open window, Settings, Quit.
- **Menu bar icon or Dock icon**: both are settings, and at least one stays on.
  Turning off the last one turns the other on. Without a menu bar icon the
  window opens at launch.
- **Presence**: the app tells the agent when someone works at the Mac or plays
  full screen, so the agent can hold back new jobs while the Mac is in use.
- **Live updates**: the app follows the agent's event stream and reconnects with
  increasing delays when it drops; as a fallback it asks every 5 seconds.
- **Setting up**: while this Mac is in no network, *Set up…* opens Terminal with
  `pcn setup`. That takes an app with the programs in it, see `PROGRAMS` below.
- **When something is missing**, a stopped agent or an unreachable hub, the app
  says so in one line, keeps trying and recovers by itself.
- **Languages**: English and German, as macOS or chosen in the settings; the
  change applies at once.

## Requirements

- macOS 26 or later.
- Xcode 26 or later. The command line tools alone are not enough, because the
  build needs `xcstringstool` and the macOS 26 SDK.

There are no third-party dependencies.

## Build and run

```sh
cd apps/macos
./build.sh                  # builds "build.noindex/Private Compute Network.app"
./build.sh --install        # builds, replaces the copy in /Applications and starts it
./build.sh --open           # builds and starts it from the build folder
./build.sh --open --mock    # builds and starts it with simulated data
./build.sh --dmg            # builds it and a disk image; needs dmgbuild (pip install dmgbuild)
```

`build.sh` does the following:

1. Compiles in release mode.
2. Assembles the `.app` bundle: an `Info.plist` with `LSUIElement`, so the app
   starts without a Dock icon and shows one when that is chosen in its settings;
   the String Catalog and its compiled strings; the menu bar symbols; the icon.
3. Signs the bundle ad hoc (`codesign --sign -`). No developer account or
   notarisation is needed to run it on your own Mac.

It reads these settings from the environment:

| Variable | Default |
|---|---|
| `BUNDLE_ID` | `local.pcn.menubar` |
| `APP_NAME` | `Private Compute Network` |
| `VERSION` | the last version tag and the commits since |
| `OUT` | `apps/macos/build.noindex` |
| `PROGRAMS` | none: a folder with `pcn`, `pcn-hub`, `pcn-agent` and `THIRD_PARTY_LICENSES` that go into the app |
| `SIGN_IDENTITY` | `-`, ad hoc: a "Developer ID Application" certificate for other people's Macs |
| `NOTARY_KEY_FILE`, `NOTARY_KEY_ID`, `NOTARY_ISSUER_ID` | none: the App Store Connect key that has the disk image notarized |

Example: `BUNDLE_ID=com.example.pcn ./build.sh`. The disk image of a release comes from
`deploy/release/mac-app.sh`.

Install with `./build.sh --install` before you turn on "Open at login". Login
items point to the app where it was when you turned them on, and the build
folder is not found by Spotlight, so searching for the app opens the installed
copy.

### Tests

```sh
swift build
swift test
```

The tests cover:

- decoding of every API type, including Go durations, Go `null` lists and
  RFC 3339 times;
- the event stream parser and the local API client, routes and errors included;
- how the menu bar state is derived, and notification decisions;
- the app settings, the icon rule and the text lookup in both languages, with a
  check that every key has English and German;
- everything the window shows: sidebar, overview figures, timeline, lists,
  estimates and waiting reasons, history paging, projects;
- this Mac's settings: loading, a refused change, clearing the cache;
- the presence report;
- the app model against a fake backend, and the mock network.

`swift run PCNMenuBar` also works for a quick look. Without the app bundle,
though, the app shows English only, and notifications and Open at login are
unavailable.

## Demo data

Start the app with `--mock`, or set `PCN_MOCK=1`, to use a simulated network
instead of the real agent. The simulation has three devices: a VPS, a Windows
PC that goes to sleep and can be woken, and this Mac. Jobs arrive, run, finish
and sometimes fail. A device invited in the settings answers after a few
seconds; its number is 123456.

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
| `busy` | five devices, one never set up, fifty waiting jobs and very long names |
| `empty` | only this Mac, and no jobs at all |

```sh
open "build.noindex/Private Compute Network.app" --args --mock-scenario=hub-down
```

Two more arguments help to look at one place without clicking, with the mock
only: `--page=overview`, `jobs`, `history`, `projects`, `statistics` or `device` opens the window on that
page (`--page=jobs+log` or `history+log` with a log beside it), and
`--settings=general`, `appearance`, `thisMac`, `notifications`, `network` or
`about` opens the settings window on that tab. Settings can be given as
arguments too, for example `-theme light -accent green -fontSize large`.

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
   - `GET /v1/local/status`, `GET /v1/devices`, `GET /v1/jobs` (with time
     filters and paging for the history)
   - `GET /v1/events` (server-sent events) and `GET /v1/jobs/{id}/logs`
   - `GET /v1/stats` and `GET /v1/load` for the charts and the sidebar curves
   - `POST /v1/devices/{name}/pause`, `POST /v1/devices/{name}/wake`,
     `POST /v1/jobs/{id}/cancel`
   - `GET` and `PUT /v1/local/settings`, `POST /v1/local/cache/clear`
   - `PUT /v1/devices/{name}/appearance` (color and automatic waking)
   - `POST /v1/local/presence`

How it reacts when something is missing:

| Situation | What the window shows |
|---|---|
| No `local-api.json` | "Not set up", with *Set up…* when the app has the programs; "Only sends jobs" when this Mac is in the network without an agent |
| Agent not answering | "Agent not running" |
| Token refused | "Access denied" |
| `/v1/local/status` reports `hub_reachable: false`, or a forwarded route answers `502 hub_unreachable` | "Hub unreachable", with the last known state dimmed |
| Wake route answers 404, 405 or 501 | the Wake button is disabled with a short hint |
| A settings change is refused (400 with `fields`) | the control goes back to the stored value, the agent's reason shows below it |
| Clear cache while a job runs (409) | "A job is running; clear the cache when it is done." |

## Layout

| Path | Contents |
|---|---|
| `Sources/PCNKit/Models` | API types and tolerant decoding (Go durations, byte sizes, RFC 3339 times) |
| `Sources/PCNKit/LocalAPI` | config file, HTTP client, event stream parser, errors |
| `Sources/PCNKit/State` | the app model (`NetworkModel`), this Mac's settings (`DeviceSettings`), menu bar state, reconnect delays, notification decisions |
| `Sources/PCNKit/Display` | everything the window shows, computed and tested: texts, formats, sidebar, overview, timeline, lists, pages and their data |
| `Sources/PCNKit/Settings` | the app's own settings and the icon rule |
| `Sources/PCNKit/Mock` | the simulated network for `--mock` |
| `Sources/PCNMenuBar` | the SwiftUI app: menu bar scene, settings, notifications, login item, presence |
| `Sources/PCNMenuBar/Window` | the window: sidebar, pages, charts, log pane |
| `Sources/PCNMenuBar/Settings` | the settings window and its rows |
| `Sources/PCNMenuBar/Views` | the menu bar view and shared components |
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
