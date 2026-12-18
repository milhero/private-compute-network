# Private Compute Network for Windows

A small tray app that shows what your compute network is doing and lets you
control this PC's part in it. It is the Windows counterpart of the
[macOS menu bar app](../macos/README.md) and shows the same things.

On Windows, `pcn-agent` runs inside WSL2. The app runs on the Windows side and
talks to the agent's local API on `127.0.0.1`.

## What it does

- **Tray icon**: a monochrome symbol in the notification area that shows this
  PC's state: idle, computing, paused, not taking jobs (for example while a game
  runs), hub unreachable, or agent not running. It comes in a light and a dark
  variant and follows the taskbar colour. Hovering shows the state as text.
- **Window**: a left click on the icon opens a small Mica window above the
  taskbar, in light or dark like Windows. It closes when it loses focus, on
  Escape, or with another click on the icon. A right click on the icon offers
  Open and Quit.
  - **Header**: the state of the network as seen from this PC.
  - **Devices**: every device, with a status dot, CPU load and current job.
  - **Running jobs**: time elapsed against the job's time limit, and the time
    remaining once the hub sends a forecast for the job ("longer than expected"
    once the job runs past it). A dim line below says how soon the job would be
    done on the other devices: `elsewhere: mac 14 min · not on vps`.
  - **Queue**: jobs waiting for a device, each with a dim line that says how
    soon it would be done on each device, best first:
    `pc 18 min (waits 9 min) · mac 25 min (wakes up) · not on vps`. Hovering over
    the line shows why the devices after "not on" cannot take the job.
  - **Pause this PC**: pause now, or after the current job.
  - **Wake**: wakes a sleeping device. Only devices that have been set up for
    waking (`pcn wake`) are offered, never this PC itself. When the agent does
    not offer this yet, the button is disabled and says why.
  - **Settings**: notifications when a job finishes or fails, Open at sign-in,
    and which device to wake if there are several.
  - **Quit**.
- **Live updates**: the app follows the agent's event stream and reconnects
  with increasing delays (1 s up to 30 s) when the stream drops. As a fallback
  it also asks for status, devices and jobs every 5 seconds.
- **Presence**: every 20 seconds, while the agent answers, the app tells it
  whether a full-screen program, a presentation or "do not disturb" is active,
  and how long ago the last keyboard or mouse input was
  (`POST /v1/local/presence`). The agent uses this to leave the PC alone while
  someone uses it; see [power.md](../../docs/power.md). Nothing else is sent,
  and nothing leaves the PC.
- **Notifications**: Windows notifications for jobs that finish (quietly) or
  fail (with a sound). Clicking one opens the window.
- **Quiet failures**: a missing setup, a stopped agent or an unreachable hub
  each show a calm message in the window. The app keeps trying in the
  background and recovers by itself.
- **One copy**: starting the app again opens the window of the copy that
  already runs.
- **Languages**: English and German. The Windows display language decides.

## Requirements

To build:

- Windows 10 (version 2004 or later) or Windows 11, x64 or ARM64.
- The .NET SDK 10 or later. Visual Studio is not needed.

To run: nothing. The build is self-contained; it brings .NET and the Windows
App SDK along. Mica needs Windows 11; on Windows 10 the window has a plain
background.

## Build and run

In PowerShell, on the PC:

```powershell
cd apps\windows
.\build.ps1             # tests, then publishes to publish\win-x64
.\build.ps1 -Install    # also installs for this user and starts the app
```

`build.ps1` does the following:

1. Runs the tests (`-SkipTests` leaves them out).
2. Publishes `PCN.Tray` with `dotnet publish` as an unpackaged, self-contained
   app: a folder with `PCN.Tray.exe` and everything it needs.
3. With `-Install`: copies that folder to
   `%LOCALAPPDATA%\Programs\Private Compute Network`, adds a Start menu entry
   "Private Compute Network" and starts the app. A copy already running from
   there is stopped first. Over SSH, where there is no desktop, the app is
   installed but not started; start it from the Start menu.

| Parameter | Default |
|---|---|
| `-Runtime` | `win-x64` (or `win-arm64`) |
| `-Configuration` | `Release` |
| `-Output` | `apps\windows\publish\<runtime>` |
| `-SkipTests` | off |
| `-Install` | off |

If PowerShell refuses to run the script, allow it for this window only:
`Set-ExecutionPolicy -Scope Process Bypass`.

Without the script:

```powershell
dotnet publish PCN.Tray\PCN.Tray.csproj -c Release -r win-x64 --self-contained -o publish\win-x64
```

Install the app (or move the folder to where it should stay) before you turn
on "Open at sign-in". The entry points to the app where it was when you turned
it on.

### The icon in the notification area

Windows 11 puts new tray icons into the overflow menu (the `^` next to the
clock). To keep it visible, drag it onto the taskbar, or turn it on under
Settings > Personalisation > Taskbar > Other system tray icons.

### Open at sign-in

The app is not packaged, so "Open at sign-in" is a value named
`Private Compute Network` under
`HKEY_CURRENT_USER\Software\Microsoft\Windows\CurrentVersion\Run`. It starts
the app with `--background`: the icon appears, the window stays closed. Task
Manager's "Startup apps" page can switch the entry off; turning the option on
in the app switches it on again.

### Tests

The tests cover `PCN.Core` and run on any system with the .NET SDK, including
macOS and Linux:

```sh
cd apps/windows
dotnet test
```

They cover:

- decoding of every API type against realistic fixtures, including Go
  durations, Go `null` lists, byte sizes and RFC 3339 times;
- the event stream parser;
- the local API client: bearer token, error mapping, reading `local-api.json`
  again after a 401 or a refused connection, timeouts;
- the app model against a fake backend: agent not running, hub unreachable,
  recovery, pause and wake, reconnect delays;
- notification decisions;
- presence payloads, the idle time across the 49.7-day tick wraparound and the
  20-second report loop;
- the English and German strings (every key present, same placeholders);
- settings and the sign-in command line.

Elsewhere than on Windows, `dotnet build` also compiles `PCN.Tray`, which checks
its C# against the Windows App SDK. The XAML compiler and the resource indexer
only run on Windows, so that build does not produce a working app.

## How it finds the local API

The app never talks to the hub and never handles certificates. It only talks to
the local `pcn-agent`, as described in "Local API (desktop apps)" in
[`docs/api.md`](../../docs/api.md):

1. The agent in WSL2 writes a copy of its local API file to
   `%LOCALAPPDATA%\Private Compute Network\config\local-api.json`:
   `{"url": "http://127.0.0.1:7444", "token": "…"}`. To use another folder, set
   the environment variable `PCN_CONFIG_DIR` to it before starting the app.
2. Every request sends `Authorization: Bearer <token>`. The token changes when
   the agent restarts, so the file is read again after a 401 or a refused
   connection, and the request is repeated once with the new values. The app
   accepts only addresses on this machine (`127.0.0.1`, `::1`, `localhost`).
3. It uses these routes:
   - `GET /v1/local/status`, `GET /v1/devices`, `GET /v1/jobs?limit=100`
   - `GET /v1/events` (server-sent events)
   - `POST /v1/devices/{name}/pause`
   - `POST /v1/devices/{name}/wake`
   - `POST /v1/local/presence`

How it reacts when something is missing:

| Situation | What the window shows |
|---|---|
| No `local-api.json` | "No agent found" |
| Agent not answering | "Agent not running" |
| Token refused, also after reading the file again | "Access denied" |
| `/v1/local/status` reports `hub_reachable: false`, or a forwarded route answers `502 hub_unreachable` | "Hub unreachable", with the last known state dimmed |
| Wake route answers 404, 405 or 501 | the Wake button is disabled with a short hint |

The token is never written to a log or shown in the window.

## Settings

Kept in `%LOCALAPPDATA%\Private Compute Network\tray\settings.json`:
notifications on or off, the preferred pause mode, and which device to wake.
"Open at sign-in" lives in the registry (see above), and Windows keeps its own
switch for the app's notifications under Settings > System > Notifications.

An error that would have ended the app is written to `crash.log` in the same
folder instead, and the app keeps running.

## Layout

| Path | Contents |
|---|---|
| `PCN.Core/Models` | API types: devices, jobs and their estimates, local status, events, Go durations |
| `PCN.Core/Wire` | tolerant JSON decoding (RFC 3339 times, byte sizes) |
| `PCN.Core/LocalApi` | `local-api.json`, HTTP client, event stream parser, errors |
| `PCN.Core/State` | the app model (`NetworkModel`), tray state, reconnect delays, notification decisions |
| `PCN.Core/Presence` | the presence report and the 20-second loop, behind `IPresenceSource` |
| `PCN.Core/Display` | all texts the window shows, built from the string resources |
| `PCN.Core/Settings` | the settings file and the sign-in command line |
| `PCN.Core.Tests` | unit tests (xUnit) and fixtures |
| `PCN.Tray` | the WinUI 3 app: start-up and single instance (`Program.cs`, `App.xaml.cs`), tray icon, window |
| `PCN.Tray/Views` | the window's sections and shared parts |
| `PCN.Tray/Services` | Win32 calls (presence, window placement), notifications, Open at sign-in, strings |
| `PCN.Tray/Strings` | English (`en-US`) and German (`de-DE`) strings (`Resources.resw`) |
| `PCN.Tray/Assets` | app icon and the tray icons, rendered from [apps/design](../design/README.md) |

## Translations

The strings are in `PCN.Tray/Strings/en-US/Resources.resw` and
`PCN.Tray/Strings/de-DE/Resources.resw`. Every key also has a constant in
`PCN.Core/Display/TextKeys.cs`. When you add a string, add it to both files and
to `TextKeys`; the tests fail when a key or a placeholder is missing in one of
them.

The agent reports some short reasons, such as "on battery" or "gaming", as plain
English. The app translates the ones it knows (`Reason_*` keys) and shows any
other reason as the agent sent it.

## Icons

The app icon and the tray icons come from the logo templates and colors in
[apps/design](../design/README.md). They are rendered on macOS, together with the Mac icons:

```sh
swift apps/design/make-icons.swift
```

It writes `PCN.Tray/Assets/AppIcon.ico`, `AppIcon.png` (used for notifications) and
`PCN.Tray/Assets/Tray/<state>-<light|dark>.ico`, where the state is `idle`, `paused`, `blocked`,
`error` or `computing-<accent>`.
