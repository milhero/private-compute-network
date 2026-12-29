# Private Compute Network for Windows

A window and a tray icon that show what your compute network is doing and let
you control this PC's part in it. It is the Windows counterpart of the
[macOS app](../macos/README.md) and shows the same things.

On Windows, `pcn-agent` runs inside WSL2. The app runs on the Windows side and
talks to the agent's local API on `127.0.0.1`.

## What it does

### The window

A normal window with the app's own title bar, a sidebar and the pages. It
opens from the Start menu, from the tray icon or from a notification, and
remembers its size and place. Closing it keeps the app in the tray; under
Settings > General it can quit instead.

- **Sidebar**: the pages, the number of waiting jobs, and every device with its
  state, what it computes and its load; at the bottom Settings and whether the
  hub is connected. A click on a device opens its page; a right click pauses or
  resumes it, lets it compute for longer, or wakes it.
- **Now**: one sentence says how things are: what computes, how much waits,
  what failed. Failed jobs stay on top until they are settled. Below that the
  devices with their running jobs, progress and time left; the queue, each job
  with why it waits and when it would be done; and a timeline of today.
- **Assign**, on every waiting job: the devices with the time the job would be
  done on each. It can go to one of them, start there without waiting although
  the device is paused, in use or full, or be put before all others. What does
  not work is greyed out and says why. *Automatic* leaves it to the hub.
- **History**: the timeline of any day and every run, newest first, filtered
  by time span, project, device and result. A row opens the log.
- **Statistics**: for today, the last 3, 7 or 30 days or ever: jobs, compute
  time, the share that succeeded and the time saved, over time, by device and
  by project with its typical time on each device.
- **Device**: one device: its load, memory and temperatures now and over the
  last hour, day or week, what slows jobs on it, what is open to jobs, and its
  recent jobs. *Keep computing until* makes an exception for tonight: a pause
  that comes meanwhile, such as a home automation at bedtime, waits until then.
- **Logs** open in a pane on the right; the log of a running job follows along.
  A button copies the text. *Details* above it shows what the job uses and how
  long it takes on each device.
- **Settings**, in tabs:
  - *General*: language, the format of dates and numbers, start with Windows,
    and what closing the window does.
  - *Appearance*: light, dark or like Windows, and the font size.
  - *This PC*: whether it computes for the network (pausing asks whether now
    or after the current job when one runs here), how it behaves while someone
    uses it (full power, only spare power, or only when nobody is there), the
    limits for jobs (CPU cores, memory for WSL, the graphics card) and the
    cache with its size limit and a button to clear it. The agent checks every
    change; a refused one is undone and says why.
  - *Notifications*: when a job fails, when a job is done.
  - *Network*: the hub's address and since when it is connected, every device
    with its roles, version and when it was last seen, which device to wake
    and whether the hub may wake a device by itself. *Add a device* shows the
    command for the new one and asks for the number it shows; *Remove a device*
    takes one out. Both need the role `admin`.
  - *About*: the versions of the app and the agent, the app's folder, and the
    documentation.

Long names end in an ellipsis and show in full when pointed at. The window does
not get smaller than 960 by 640.

Ctrl+1 to Ctrl+4 open the pages and the settings, F5 loads the open one again, Esc closes the log.

### The tray icon

A monochrome symbol in the notification area shows this PC's state: idle,
computing, paused, not taking jobs (for example while a game runs), hub
unreachable, or agent not running. It comes in a light and a dark variant and
follows the taskbar colour; while computing, its hub and computer are blue. Hovering
shows the state as text. A left click opens the window; the right-click menu
has Open, Pause this PC (now or after the job) or Resume, Keep computing until,
and Quit. While this PC is in no network, *Set up…* takes the place of Pause.

### In the background

- **Live updates**: the app follows the agent's event stream and reconnects
  with increasing delays (1 s up to 30 s) when the stream drops. As a fallback
  it also asks for status, devices and jobs every 5 seconds. Figures and
  charts are kept for 30 seconds and loaded again when a job ends.
- **Presence**: every 20 seconds, while the agent answers, the app tells it
  whether a full-screen program, a presentation or "do not disturb" is active,
  how long ago the last keyboard or mouse input was, and the CPU load of all of
  Windows (`POST /v1/local/presence`). The agent uses this to leave the PC alone
  while someone uses it and to report the load of the whole PC rather than of
  WSL alone; see [power.md](../../docs/power.md). Nothing else is sent, and
  nothing leaves the PC.
- **Notifications**: Windows notifications for jobs that finish (quietly) or
  fail (with a sound), as chosen in the settings. Clicking one opens the
  window.
- **Setting up**: while this PC is in no network, *Set up…* on the page *Now* and
  in the tray menu opens a terminal with `pcn setup`. That takes the programs
  the installer puts next to the app.
- **When something is missing**, a stopped agent or an unreachable hub, the app
  says so in one line with a button to try again. It keeps trying in the
  background and recovers by itself.
- **One copy**: starting the app again opens the window of the copy that
  already runs. A copy started with another `PCN_CONFIG_DIR` (see below) is a
  copy of its own, which helps when trying the app against a test agent.
- **Languages**: English and German, like Windows or chosen in the settings.
  The window changes language at once, without a restart.

## Requirements

To build:

- Windows 10 (version 2004 or later) or Windows 11, x64 or ARM64.
- The .NET SDK 10 or later. Visual Studio is not needed.

To run: nothing. The build is self-contained; it brings .NET and the Windows
App SDK along.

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
   `licenses\write.ps1` adds `THIRD_PARTY_LICENSES`, with the texts from the
   NuGet packages. A package without one stops the build.
3. With `-Install`: copies that folder to
   `%LOCALAPPDATA%\Programs\Private Compute Network`, adds a Start menu entry
   "Private Compute Network" and starts the app. A copy already running from
   there is stopped first. Over SSH, where there is no desktop, the app is
   installed but not started; start it from the Start menu.

| Parameter | Default |
|---|---|
| `-Version` | the commit, as `pcn --version` shows it; `dev` without a repository |
| `-Runtime` | `win-x64` (or `win-arm64`) |
| `-Configuration` | `Release` |
| `-Output` | `apps\windows\publish\<runtime>` |
| `-SkipTests` | off |
| `-Install` | off |

### The installer

`installer.iss` packs a published app and the programs for the command line with
[Inno Setup](https://jrsoftware.org/isinfo.php) 6.7 or later. From the
repository root `make build` makes the programs, on any system; then on the PC:

```powershell
ISCC /DVersion=1.2.3 /DArch=x64 /DApp=publish\win-x64 /DPrograms=..\..\dist\windows-amd64 installer.iss
```

It installs for the current user, to the folder `build.ps1 -Install` uses, with
the programs in `bin`, and adds that to the user's `PATH`. An update leaves
running programs alone and starts the hub and the agent again. The first page
links to `THIRD_PARTY_LICENSES`: Microsoft wants the users of the Windows App
SDK to accept its terms.
`tests/setup/installer.ps1` tries installing, updating and removing on a
throwaway PC.

If PowerShell refuses to run the script, allow it for this window only:
`Set-ExecutionPolicy -Scope Process Bypass`.

Without the script:

```powershell
dotnet publish PCN.Tray\PCN.Tray.csproj -c Release -r win-x64 --self-contained -o publish\win-x64
```

Install the app (or move the folder to where it should stay) before you turn
on "Start with Windows". The entry points to the app where it was when you turned
it on.

### The icon in the notification area

Windows 11 puts new tray icons into the overflow menu (the `^` next to the
clock). To keep it visible, drag it onto the taskbar, or turn it on under
Settings > Personalisation > Taskbar > Other system tray icons.

### Start with Windows

The app is not packaged, so "Start with Windows" is a value named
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
  20-second report loop, and the Windows load from two CPU time readings;
- the page models: periods and their comparison, figures, charts, the
  timeline, projects, history filters and paging, the sidebar;
- the bounds of the settings sliders, which mirror the agent's;
- the English and German strings (every key present, same placeholders), the
  texts for reason codes and for load problems;
- settings, including the window's place on a changed screen, and the sign-in
  command line.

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
3. It uses the routes in "Local API (desktop apps)": status, settings, cache
   and presence of this PC, and the hub's devices, jobs, logs, events, stats,
   load, pause, wake, appearance and cancel, which the agent forwards.

How it reacts when something is missing:

| Situation | What the window shows |
|---|---|
| No `local-api.json` | "Not set up", with *Set up…* when the programs are next to the app; "Only sends jobs" when this PC is in the network without an agent |
| Agent not answering | "Agent not running"; pages say the agent on this PC is not answering |
| Token refused, also after reading the file again | "Access denied" |
| `/v1/local/status` reports `hub_reachable: false`, or a forwarded route answers `502 hub_unreachable` | "Hub unreachable" at the bottom of the sidebar; pages show what this PC knows and say that the hub cannot be reached |
| A route answers 404, 405 or 501 (an older agent) | "This agent version can't do this yet" where it is needed |
| A settings change is refused (`400`) | the control goes back, with "The agent did not accept this value" below it |

The token is never written to a log or shown in the window.

## Settings

Kept in `%LOCALAPPDATA%\Private Compute Network\tray\settings.json`: language,
formats, theme, font size, what closing the window does, notifications, the
preferred pause mode, which device to wake, the failed jobs that are settled,
and the window's size and place. "Start with Windows" lives in the registry (see
above), and Windows keeps its own switch for the app's notifications under
Settings > System > Notifications.

The settings of this PC as a compute device (mode, limits, cache) are not kept
by the app: they belong to the agent, which saves them in `agent.local.yml`.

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
| `PCN.Core/Display` | all texts the window shows, built from the string resources, and the page models (now, assigning, exceptions, sidebar, timeline, statistics, history filters, settings sliders) |
| `PCN.Core/Design` | the design tokens, generated from [apps/design](../design/README.md) (`Tokens.g.cs`) |
| `PCN.Core/Settings` | the settings file and the sign-in command line |
| `PCN.Core.Tests` | unit tests (xUnit) and fixtures |
| `PCN.Tray` | the WinUI 3 app: start-up and single instance (`Program.cs`, `App.xaml.cs`), tray icon, window |
| `PCN.Tray/Views` | the window: title bar, sidebar, one `*Screen` per page, the log pane, charts, setting rows and shared parts |
| `PCN.Tray/Services` | Win32 calls (presence, Windows load, window placement), notifications, Start with Windows, strings, the page data cache |
| `PCN.Tray/Strings` | English (`en-US`) and German (`de-DE`) strings (`Resources.resw`) |
| `PCN.Tray/Assets` | app icon and the tray icons, drawn by [apps/design](../design/README.md) |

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

The app icon and the tray icons are drawn by [apps/design](../design/README.md), together with those of the
Mac app and the web pages. From the repository root:

```sh
go run ./apps/design/cmd/icons
```

It writes `PCN.Tray/Assets/AppIcon.ico`, `AppIcon.png` (used for notifications and in the title bar) and
`PCN.Tray/Assets/Tray/<state>-<light|dark>.ico`, where the state is `idle`, `computing`, `paused` or `error`.
