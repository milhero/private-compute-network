# pcn for coding agents

`pcn mcp` serves the pcn tools over MCP (stdio), so a coding agent can run tests, builds and renders
on the network instead of on the machine it works on. Register it once per machine:

```bash
claude mcp add --scope user pcn -- pcn mcp
```

Tools: `pcn_devices`, `pcn_estimate`, `pcn_run`, `pcn_jobs`, `pcn_job`, `pcn_logs`, `pcn_cancel`.

## Block for a project's CLAUDE.md

Every project with a `.pcn.yml` gets this block in its `CLAUDE.md`, so the agent knows that pcn
exists and when to use it. Replace the job names with the project's own.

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
