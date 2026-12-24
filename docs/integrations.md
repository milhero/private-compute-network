# Integrations

Everything here uses the `pcn` command of the machine it runs on, with the certificate it got when the
machine joined.

## Editors

The first line that `pcn init` writes points an editor to the schema of `.pcn.yml`. It then completes the
keys, explains them and marks what is wrong. VS Code needs the YAML extension by Red Hat for that,
Neovim and others the `yaml-language-server`. An editor that does not read the line takes the schema from
[schema/pcn.schema.json](../schema/pcn.schema.json) by hand.

A task for VS Code, so that *Run Test Task* runs the job (`.vscode/tasks.json`):

```json
{
  "version": "2.0.0",
  "tasks": [
    {
      "label": "pcn: test",
      "type": "shell",
      "command": "pcn run test --wait",
      "group": { "kind": "test", "isDefault": true }
    }
  ]
}
```

## Git

As `.git/hooks/pre-push` (executable), this pushes only what passes:

```sh
#!/bin/sh
exec pcn run test --wait
```

The job gets the files as they are in the folder, with changes that are not committed yet. With
[`reuse`](project-file.md) in the job, a second push of the same files does not run it again.
`git push --no-verify` skips the hook.

## Scripts

`pcn run <job> --wait` exits with the code of the job; [the other codes](project-file.md#results-and-exit-codes)
say what went wrong with pcn itself. With `--json` the finished job goes to stdout and the log to
stderr:

```bash
pcn run test --wait --json | jq -r '"\(.state) on \(.device)"'
```

`devices`, `jobs`, `job`, `estimate`, `sensors`, `surface` and `verify` know `--json` too. Programs that do
not want to start a command can ask the hub itself: [API](api.md).

## Home Assistant

One device per machine with its state and current job, a switch to pause it and events for
automations: [Home Assistant](home-assistant.md).

## Coding agents

`pcn mcp` serves the pcn tools over MCP (stdio), so a coding agent can run tests, builds and renders
on the network instead of on the machine it works on. Once per machine:

```bash
pcn mcp install
```

This sets up every program below that is on the machine, for the user and therefore in every project.
`pcn mcp install cursor` does it for one of them only. Running it again is safe and needed after `pcn`
has moved; `pcn mcp uninstall` takes everything out again.

| | How it is set up |
|---|---|
| Claude Code (`claude`) | `claude mcp add`, a note in `~/.claude/CLAUDE.md` and [a hook](#the-hook-in-claude-code) in `~/.claude/settings.json` |
| Codex (`codex`) | `codex mcp add` |
| GitHub Copilot in VS Code and the terminal (`copilot`) | `~/.copilot/mcp-config.json` |
| Cursor (`cursor`) | `~/.cursor/mcp.json` |
| Gemini CLI (`gemini`) | `gemini mcp add` |
| opencode (`opencode`) | `opencode mcp add` |

Everything else in these files stays as it is. A file with comments in it is not touched; pcn says so.

Any other program that starts MCP servers, such as Zed or a JetBrains IDE, takes the command `pcn` with the
argument `mcp` in its settings. Many read this form:

```json
{
  "mcpServers": {
    "pcn": { "command": "pcn", "args": ["mcp"] }
  }
}
```

An agent that does not know MCP can call `pcn run <job> --wait` like a script.

### The hook in Claude Code

Notes are read at the start of a session and forgotten hours later. The hook works at the moment it
matters: Claude Code runs `pcn mcp hook` before every shell command. A command is held back, and the
agent told which job to run instead, only when all of this is true:

- it is a command some job in the project's `.pcn.yml` lists under `replaces`, with no file name, filter
  or other argument on top, and nothing in the script sets a variable for it (`DB_NAME=x npm test`);
- another device can start the job within two minutes; one tagged `vps`, a server, does not count;
- both sides have earlier runs to go by, the run takes more than a minute here, and the job is done
  there at most a quarter later. Run a new job once by hand, otherwise there is nothing to compare;
- a device that has to be woken for it saves at least as much time as it needs to boot, and never less
  than two minutes. The hub uses the same rule for every job a device that is up could take.

In every other case the command runs as if there were no hook, also when the hub does not answer
within four seconds. The command is read with a shell parser and never run for this; text that only
mentions a command (`grep "npm test"`, a script written with a heredoc) does not count, and what depends on
a variable is left alone. Scripts such as a `deploy.sh` are not looked into. `PCN_DISABLE=1` in front of a
command runs it here; set in the environment of the session it turns the hook off.

After a test run or build of more than two minutes in a project without `.pcn.yml`, the agent gets a
hint that one would help, once a week per project.

`pcn_run` turns a job down, and says to run it on this machine, when it should wait for the result and
no device can take the job now (all paused or off), or when only a sleeping device could and waking it
does not pay off. Naming the device skips the second check.

Work a coding agent starts, through the hook or with `pcn_run`, wakes a sleeping device only between
8 and 22 o'clock local time; `PCN_WAKE_HOURS=7-23` changes that (`0-24` always, `0-0` never). `pcn run` in
a script wakes at any hour unless it is given `--no-wake`.

### The tools

`pcn_devices`, `pcn_estimate`, `pcn_run`, `pcn_jobs`, `pcn_job`, `pcn_logs`, `pcn_cancel`, `pcn_extend`, `pcn_assign`.

`pcn_run` takes `failed` to repeat only the parts of a split job that did not succeed, and `fresh` to run a
job although `.pcn.yml` lets it reuse an earlier result. Tools that only read are marked as such;
`pcn_cancel` is marked destructive.

With `pcn_extend` an agent records what you say in the chat, for example "you may compute until 2 tonight". The
hub keeps it, so every other session knows it too and `pcn_devices` shows it ([power.md](power.md#an-exception-for-once)).
`pcn_assign` gives a waiting job to the device you name. The instructions tell the agent to use neither on its own.

The tools come with instructions that say when to use pcn, what the exit codes mean, and what a minimal
`.pcn.yml` looks like, so the agent can offer one in a project that has none.

The agent starts `pcn mcp` by itself and talks to it through a pipe. Typed at a terminal, the command
says so and offers `pcn mcp install` instead of waiting in silence.

### A note in a project (optional)

A project can name its own jobs in its `AGENTS.md` or `CLAUDE.md`, for machines without the tools or
for details the tools cannot know. Replace the job names with the project's own.

```markdown
## Tests, builds and renders: pcn

This project runs heavy work through the Private Compute Network (pcn): the hub picks the device
that finishes first. Jobs are defined in `.pcn.yml`.

- Run the full test suite with `pcn run tests --wait` (or the MCP tool `pcn_run`), not directly on
  this machine. Quick single tests while working may still run locally.
- `pcn estimate <job>` (`pcn_estimate`) shows where a job would run and how long it takes.
- The exit code is the job's own; 124 means timeout, 125 a pcn problem, 130 cancelled.
- Reports and artifacts declared under `outputs` are written back into the project.
- With the hub unreachable, `pcn run --wait` runs the job here and reports it later.
- Never put secrets into `.pcn.yml`; name them under `secrets` and store the values with
  `pcn secret set <project> <NAME>`.
```
