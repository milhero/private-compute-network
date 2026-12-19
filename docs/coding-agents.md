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
