# Private Compute Network

A private compute pool for test suites, builds and video renders. Jobs are queued on a small hub at home and run on whichever owned device will finish them first, each in a fresh, isolated container that is removed afterwards.

- **pcn-hub**: queue, scheduler, certificate authority and API
- **pcn-agent**: runs jobs on Linux, WSL2 and macOS
- **pcn**: CLI, terminal UI and MCP server
- **Apps**: macOS menu bar, Windows tray, Home Assistant integration

See [docs/architecture.md](docs/architecture.md) for the design and [docs/setup.md](docs/setup.md) for installation.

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
homeassistant/  Home Assistant integration
docs/           architecture, API, setup, plans
```

## Development

```
make test
make build
```
