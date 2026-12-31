# When something fails

What pcn does when a part goes away, and which test shows it. Timings: a device counts as offline
30 s after its last heartbeat (every 10 s); its jobs move to another device after 45 s. A job is
started at most 3 times, then it ends as `lost`.

## What a message means

`pcn doctor` on the computer in question shows most of this at once, `pcn-agent check` what concerns
running jobs.

| Message | What helps |
|---|---|
| `git is missing on this computer` | the command in the same message. The computer that sends jobs needs git, one that only runs them does not |
| `no hub answered on this network`, `hub unreachable` | The hub has to run and both computers have to be in the same network. On a Mac, allow `pcn-hub` and `pcn-agent` in System Settings, Privacy & Security, Local Network. On Windows with the hub, make the network a private one in Settings, Network & internet. A guest network often keeps its devices apart; `--hub https://ADDRESS:7443` goes past the search |
| `isolation not verified`, `no` under ISOLATED in `pcn devices` | The device has not proved that jobs reach nothing at home, so it takes only jobs with `network: none`. `pcn-agent check` says what the test found; `pcn-agent service install` puts the firewall rules back |
| `Apple container is not running` | `container system start` |
| `the certificate of NAME ran out` | see [A device was away for months](#a-device-was-away-for-months) |
| `the job does not get FOLDER` | That folder is a git repository of its own, such as a submodule. A job that needs it can fetch it itself |

## The hub is gone

- **Devices** keep running their jobs. Logs are held (up to 16 MB per job, a marked gap beyond)
  and so is the result, until the hub answers again, as long as the agent runs; the job stays listed
  in the heartbeat, so the hub keeps it with its device. New jobs wait.
  Test: `TestHubOutageKeepsJobAndResult`.
- **Hub restart** (update, power cut of the mini PC): running jobs stay with their devices.
  Heartbeats missed while the hub was down do not count; a device that does not report within 45 s
  of the start loses its job as usual. Test: `TestHubRestartKeepsRunningJobs`.
- **The hub gets another address** (a laptop on another network): devices look it up by name for every
  new connection and find it again within seconds. When no answer comes they try its last address.
  Tests: `TestLookupAndBrowse`, `TestHubWithoutFixedAddressGetsAName`.
- **The hub's machine is lost**: `pcn-hub restore` brings the same hub back on another one
  ([setup.md](setup.md#backup-and-moving-the-hub)). Test: `TestRestoredHubIsTheSameHub`.
- **`pcn run --wait` on the server** runs the job there instead and records it for the hub
  (`built here, not signed` in `pcn verify`). `--no-fallback` exits with 125 instead, for scripts
  with their own fallback. If the hub took the job but its answer was lost, the hub cancels its
  copy as soon as it hears of the local run; each part is sent with a key for that. Tests:
  `TestRunFallsBackWhenHubDown`, `TestWaitFallsBackAfterHubLoss`, `TestNoFallbackExits125`,
  `TestRepeatedSubmitAndLocalReplacement`, `TestSpoolSentOnceAndClaimsExpire`.

## No device can take the job

A job waits in the queue while no device fits it: every device is busy, offline, paused, of the
wrong architecture, not allowed for the project, or allows less memory or fewer CPUs than the job
asks for. It does not fail, because a device may come back or be set up later. `pcn run --wait`
and `pcn jobs` say why it waits, for example `too little memory (the job asks for 6.0 GiB)`; the
API has the reason in the job's `waiting` field. Tests: `TestQueuedJobSaysWhyItWaits`,
`TestRunSaysWhyTheJobWaits`.

## A device loses power in the middle of a job

The hub hands the job to another device after 45 s. When the device comes back, the agent removes
leftover containers, networks and job folders before it takes work. A result it might still send is
refused, because the job's lease moved on. Tests: `TestLostAgentIsReplacedAndLateResultRejected`,
`TestSweep`, `TestLoopRequeuesOnHeartbeatLoss`.

## The Mac sleeps

From the hub's side the same as a power cut. After waking up, the agent learns with the next
heartbeat that the job went elsewhere, stops its container and cleans up.

## A device was away for months

A certificate is valid for 90 days, and a device replaces it once it is a week old. One that does not
reach the hub for about twelve weeks is let in no more. `pcn` then says since when and what to do: `pcn
remove NAME` and `pcn invite` on a computer that manages devices, `pcn setup CODE` on this one. When no such
computer is left, `pcn-hub revoke NAME` and `pcn-hub invite` do the same where the hub runs. Until then
`pcn run --wait` runs jobs on the machine itself. Test: `TestAnExpiredCertificate`.

## The PC is switched off by hand

Like a power cut for the job. If the hub had woken the PC, it forgets that once the PC is gone, so
a PC switched on by hand later is never shut down as idle by the hub. Test:
`TestPassForgetsWakeAfterSwitchOffByHand`. While someone uses the PC, it takes no jobs and running
ones are throttled ([power.md](power.md)).

## The device runs out of memory

A job never gets more memory than its limit, but other programs on the device can use up the rest. With
Docker, Linux then ends the job's programs first and leaves those of the person alone; the job fails, usually
with exit code 137. Tests: `TestRunArgsAreLockedDown`,
`TestServiceArgs`.

On a Windows PC this can also stop WSL, and the agent with it. The scheduled task that keeps WSL running
starts it again within 5 minutes, and the hub hands the job out again.

## A disk is almost full

- **Device**: below `min_disk_free` (default 5G) it trims its cache, then deletes the images it fetched, and if that is not enough it
  takes no new jobs. `pcn devices`, `pcn top`, the apps and Home Assistant show
  `disk almost full (… free, needs …)`. With space back it takes jobs again by itself. Below half
  of `min_disk_free` the agent also stops the jobs that run, so a job that fills the disk cannot
  take the space other programs on the machine need; they fail with `stopped: disk almost full`.
  The check runs with every heartbeat (10 s). Tests: `TestDiskAlmostFullStopsNewJobs`,
  `TestDiskFillingUpStopsRunningJob`.
- **Hub**: uploads that would leave less than `min_disk_free` (default 2G) are refused with
  `quota_exceeded`, like uploads beyond `blob_quota`. `pcn run --wait` then runs the job locally. A
  job whose result the hub refuses fails (`uploading outputs: …`), so a deploy never takes the old
  files in the project for new ones. Tests: `TestUploadKeepsDiskFree`, `TestRunFallsBackWhenHubIsFull`,
  `TestOutputsThatDidNotArriveFailTheRun`.

## Cleanup

Every job ends with its containers, network and folder removed, whether it succeeded, failed, timed
out, was cancelled or crashed. `TestManyRunsLeaveNothingBehind` runs 140 such jobs side by side
and checks that no container, network, folder, open file or goroutine is left.

On a real device, `deploy/check-leftovers.sh` lists what jobs left behind and changes nothing. Run
it while the device is idle; it exits with 1 when it found something.
