# In the terminal

Every command asks for what it lacks. `pcn` alone opens a menu of all commands, `pcn setup` starts a network or
joins one, `pcn wake` lists the devices and then what can be done about the one picked, `pcn logs` lists the
recent jobs, `pcn run` the jobs of `.pcn.yml`, and `pcn secret set` takes the value hidden. Arrow keys select,
Enter chooses, Esc leaves without doing anything (exit 130).

A complete command never asks. In scripts and pipes, or with `CI` set, nothing is asked at all: the command fails
with exit 125, names what is missing and lists the possible values.

## Watching

`pcn top` shows devices, running jobs and the queue:

![pcn top with three devices, three running and two queued jobs](images/top.svg)

| | |
|---|---|
| `pcn devices` | the devices and what they do |
| `pcn estimate JOB` | where a job would run and how long it would take on each device |
| `pcn jobs`, `pcn logs [ID]` | recent jobs, and the log of one |
| `pcn job ID` | what a job uses and how long it takes on each device; in `pcn top` the key `d` |
| `pcn sensors DEVICE` | everything a device measures, now and over the last hours, and which values proved to change how long jobs take |
| `pcn doctor` | what pcn keeps where and how much space it takes |

`pcn ui` shows the network [in the browser](browser.md) instead.
