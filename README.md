# Private Compute Network

A private compute pool for test suites, builds and video renders. Jobs are queued on a small hub at home and run on whichever owned device will finish them first, each in a fresh, isolated container that is removed afterwards.

```
pcn run e2e --wait
```

sends the current project to the hub, splits the suite over the free devices if `.pcn.yml` allows it, streams the logs and writes the results back into the working copy. When the hub is away, the job runs where it was started.

- **pcn-hub**: queue, scheduler with forecasts, certificate authority, API, wake-on-LAN
- **pcn-agent**: runs jobs on Linux, WSL2 and macOS, kept away from the home network
- **pcn**: CLI, terminal UI, pages in the browser and MCP server for coding agents
- **Apps**: macOS menu bar, Windows tray, Home Assistant integration

## What it looks like

`pcn top` in a terminal:

![pcn top with three devices, three running and two queued jobs](docs/images/top.svg)

`pcn ui` in the browser, on every system ([docs/browser.md](docs/browser.md)):

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/ui-dark.png">
  <img src="docs/images/ui-light.png" alt="The overview of pcn ui with running jobs, compute time by hour and the jobs of the day">
</picture>

`pcn demo` opens the same pages with a made-up network, for a look around before there is a second computer.

The menu bar app on a Mac:

<img src="apps/macos/docs/screenshot.png" alt="The menu bar window with devices, running jobs and the queue" width="406">

Home Assistant gets one device per machine with its state and current job, a pause switch and a wake button, plus the hub's queue, the attack surface report and events for automations ([docs/home-assistant.md](docs/home-assistant.md)).

## Documentation

- [Architecture](docs/architecture.md): components, network, jobs, isolation
- [Setup](docs/setup.md): hub, server, Mac, PC, Home Assistant
- [Project file](docs/project-file.md): `.pcn.yml`, jobs, parts, services
- [In the browser](docs/browser.md): `pcn ui` and `pcn demo`
- [Configuration](docs/configuration.md): `agent.yml` and `hub.yml`
- [Power](docs/power.md): waking the PC, shutting it down, presence
- [Signing](docs/signing.md): signed results and `pcn verify`
- [Attack surface](docs/surface.md): open ports at home and on the server
- [Failures](docs/failures.md): what happens when a part goes away
- [Integrations](docs/integrations.md): editors, Git, scripts, coding agents
- [API](docs/api.md): the hub's HTTP API
- [Releasing](docs/releasing.md): what a tag builds, signing, package managers

## Repository layout

```
api/            wire types of the v1 API and the .pcn.yml format
hub/            pcn-hub
agent/          pcn-agent
cli/            pcn (CLI, MCP server, terminal UI)
internal/       shared packages (pki, snapshot, redaction, paths, client)
images/         toolbox images
deploy/         installation per device
apps/           native desktop apps
custom_components/pcn/
                Home Assistant integration
docs/           documentation and plans
schema/         JSON schema of .pcn.yml for editors
```

## Development

```
make test
make build
```

The picture of `pcn top` is drawn from demo data:

```
PCN_TOP_SVG=$PWD/docs/images/top.svg go test ./cli -run TestTopPicture
```

More in [CONTRIBUTING.md](CONTRIBUTING.md). Security problems: [SECURITY.md](SECURITY.md).

## License

Copyright 2026 Milan Ronnenberg. [Apache License 2.0](LICENSE).
