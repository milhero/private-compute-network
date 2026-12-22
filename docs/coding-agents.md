# pcn for coding agents

`pcn mcp` serves the pcn tools over MCP (stdio), so a coding agent can run tests, builds and renders
on the network instead of on the machine it works on. Set it up once per machine, on every machine
with the `pcn` command and a certificate:

```bash
pcn mcp install
```

This registers the server with Claude Code for the user (`claude mcp add --scope user pcn -- pcn
mcp`, also used by the desktop app) and writes a short block into the user's own `~/.claude/CLAUDE.md`,
between `<!-- pcn ... -->` markers; running it again replaces only that block. Every session on the
machine then knows pcn, in every project, without a note per repository.

It also sets up a hook in `~/.claude/settings.json` and leaves everything else in that file alone.

## The hook

Notes are read at the start of a session and forgotten hours later. The hook works at the moment it
matters: Claude Code runs `pcn mcp hook` before every shell command. A command is held back, and the
agent told which job to run instead, only when all of this is true:

- it is a command some job in the project's `.pcn.yml` lists under `replaces`, with no file name, filter
  or other argument on top, and nothing in the script sets a variable for it (`DB_NAME=x npm test`);
- another device than the server can start the job within two minutes;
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
no device can take the job now (all paused or off), or when only a sleeping device could and waking it does not pay off. Naming the device
skips the second check.

Work a coding agent starts, through the hook or with `pcn_run`, wakes a sleeping device only between
8 and 22 o'clock local time; `PCN_WAKE_HOURS=7-23` changes that (`0-24` always, `0-0` never). `pcn run` in
a script wakes at any hour unless it is given `--no-wake`.

The server introduces itself to the client: title, the logo for light and dark themes, and
instructions that say when to use pcn, what the exit codes mean, and what a minimal `.pcn.yml` looks
like, so the agent can offer one in a project that has none. Read-only tools are marked as such;
`pcn_cancel` is marked destructive.

The agent starts `pcn mcp` by itself and talks to it through a pipe. Typed at a terminal, the command
says so and offers `pcn mcp install` instead of waiting in silence.

Tools: `pcn_devices`, `pcn_estimate`, `pcn_run`, `pcn_jobs`, `pcn_job`, `pcn_logs`, `pcn_cancel`.

## Block for a project's CLAUDE.md (optional)

A project may still name its own jobs in its `CLAUDE.md`, for agents on machines without the server
or for details the general note cannot know. Replace the job names with the project's own.

```markdown
## Tests, builds and renders: pcn

This project runs heavy work through the Private Compute Network (pcn): the hub picks the device
that finishes first, and the server stays free for the users. Jobs are defined in `.pcn.yml`.

- Run the full test suite with `pcn run tests --wait` (or the MCP tool `pcn_run`), not directly on
  this machine. Quick single tests while working may still run locally.
- `pcn estimate <job>` (`pcn_estimate`) shows where a job would run and how long it takes.
- The exit code is the job's own; 124 means timeout, 125 a pcn problem, 130 cancelled.
- Reports and artifacts declared under `outputs` are written back into the project.
- With the hub unreachable, `pcn run --wait` runs the job here and reports it later.
- Never put secrets into `.pcn.yml`; name them under `secrets` and store the values with
  `pcn secret set <project> <NAME>`.
```
