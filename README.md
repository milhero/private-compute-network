# Private Compute Network

Run tests, builds and renders on the computers you already own.

```sh
pcn run test --wait
```

packs the project you are in, runs the job in a fresh container on whichever of your computers finishes it
first, shows its log as it is written and brings the results back into the folder. So the suite that keeps
your laptop busy for ten minutes runs on the PC in the next room instead.

Two computers are enough, for example two laptops. There is no server to rent, no account to make and no port
to open.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/ui-dark.png">
  <img src="docs/images/ui-light.png" alt="The page Now of pcn ui: what each device computes and when it will be done, what waits and why, and the jobs of the day">
</picture>

## Getting started

1. Install pcn on both computers.

   | | |
   |---|---|
   | Mac | [Private-Compute-Network.dmg](https://github.com/milhero/private-compute-network/releases/latest/download/Private-Compute-Network.dmg), with a menu bar app |
   | Windows | [Private-Compute-Network-Setup.exe](https://github.com/milhero/private-compute-network/releases/latest/download/Private-Compute-Network-Setup.exe), with a tray app |
   | Linux, or a Mac without the app | `curl -fsSL https://raw.githubusercontent.com/milhero/private-compute-network/main/install.sh \| sh` |

   The apps are not signed yet, so both systems warn before the first start. On a Mac, open the app once, then
   choose *Open Anyway* in System Settings, Privacy & Security. On Windows, choose *More info*, then *Run anyway*.

   The package for Debian and Ubuntu and the installer for Windows on ARM are in [Setup](docs/setup.md).
2. On the first one, run `pcn setup` or click *Set up…* in the app. It makes the network and runs a small
   first job.
3. `pcn invite` shows a code. On the second one, run `pcn setup CODE` and type the number it shows on the
   first.
4. In a project of yours, `pcn init` writes a `.pcn.yml` with a job for the tests and one for the build. Then
   `pcn run test --wait`.

A computer that runs jobs needs Docker on Linux, WSL on Windows (`pcn setup` installs it) or
[Apple container](https://github.com/apple/container) on a Mac with Apple silicon and macOS 26. One that sends
them needs Git, and nothing else.

Jobs run in Linux containers, on a Mac and on Windows too. What needs Xcode, Visual Studio or PowerShell cannot
be a job.

To look around first, `pcn demo` opens the pages above with a network that is made up.

## A job

```yaml
version: 1
jobs:
  test:
    image: node:22
    run: |
      npm ci
      npm test
    cache: [npm]
  e2e:
    toolbox: browser
    run: |
      npm ci
      npx playwright test --shard=$PCN_SHARD/$PCN_SHARDS
    shards: 4
    services:
      db:
        image: postgres:18
        env: {POSTGRES_PASSWORD: test}
        ready: pg_isready
```

`pcn init` knows Node.js, Python, Go, Rust, Java and .NET. All keys are in [Project file](docs/project-file.md).

## What it does

- **Picks the computer.** pcn learns how long each job takes on each device, and counts in what is running
  there and how much two jobs slow each other down. `pcn estimate test` shows the numbers.
- **Splits a suite.** With `shards: 4` four parts run at the same time, on one computer or on several.
- **Keeps jobs apart.** Each gets a container of its own that is deleted afterwards. It reaches the internet,
  but neither your home network nor the computer it runs on, and every device tests that before it takes
  jobs.
- **Leaves you your computer.** A laptop takes no jobs on battery and a PC none while a game runs. Each stays
  within the limits you set, and a click pauses it.
- **Goes on without the network.** Away from home, `pcn run --wait` runs the job on the machine you are on, if
  that has Docker or Apple container.
- **Wakes a PC** that sleeps, and shuts it down again if nobody uses it.
- **Signs results**, so that a server can check what it deploys.

It has an app for the [Mac](apps/macos/README.md) and for [Windows](apps/windows/README.md),
`pcn ui` [in the browser](docs/browser.md) on every system, `pcn top` in the terminal, and an integration for
[Home Assistant](docs/home-assistant.md). Editors, Git hooks, scripts and coding agents (over MCP) are in
[Integrations](docs/integrations.md).

## How it works

```mermaid
flowchart LR
    you["pcn run<br/>on your laptop"] -- "files, job" --> hub["Hub<br/>on one of the computers"]
    hub --> a["Agent on the PC"]
    hub --> b["Agent on the other laptop"]
    a & b -- "log, results" --> hub
    hub -- "signed" --> you
```

The hub keeps the queue and decides where a job runs. It is a small program on one of your computers, or on a
machine that is always on if you have one. The agents run the jobs. They find the hub by themselves on the
local network, and every connection uses certificates that only your hub issues.
[Architecture](docs/architecture.md) has the details.

## When something else fits better

- Only compiling C, C++ or Rust: [sccache](https://github.com/mozilla/sccache) or
  [distcc](https://github.com/distcc/distcc) share the work file by file.
- A build in Bazel or Buck2: remote execution knows its steps, pcn only knows the whole job.
- Code from people you do not trust: use a hosted CI. Containers share the kernel of the computer they run
  on.
- Services that keep running: [Nomad](https://github.com/hashicorp/nomad) or Kubernetes. A pcn job ends.

## Documentation

[Setup](docs/setup.md) ·
[Project file](docs/project-file.md) ·
[Terminal](docs/terminal.md) ·
[Browser](docs/browser.md) ·
[Integrations](docs/integrations.md) ·
[Home Assistant](docs/home-assistant.md) ·
[Configuration](docs/configuration.md) ·
[Waking and sharing a PC](docs/power.md) ·
[Signed results](docs/signing.md) ·
[Open ports](docs/surface.md) ·
[When something fails](docs/failures.md) ·
[Architecture](docs/architecture.md) ·
[API](docs/api.md)

Bug reports, ideas and pull requests are welcome, see [CONTRIBUTING.md](CONTRIBUTING.md). Please report
security problems [in private](SECURITY.md).

## License

Copyright 2026 Milan Ronnenberg. [Apache License 2.0](LICENSE).
