using Microsoft.Extensions.Time.Testing;
using PCN.Core.LocalApi;
using PCN.Core.Models;
using PCN.Core.State;

namespace PCN.Core.Tests;

public class NetworkModelTests
{
    private readonly FakeTimeProvider time = new(Fixture.Now);
    private readonly FakeBackend backend = new();

    private NetworkModel Model() => new(backend, new NetworkModelOptions { Time = time, Jitter = () => 1 });

    private void AgentRuns(LocalStatus? status = null)
    {
        var s = status ?? Fixture.Status();
        backend.Status = () => s;
        backend.Devices = Fixture.Devices;
        backend.Jobs = Fixture.Jobs;
    }

    private static CancellationToken Ct => TestContext.Current.CancellationToken;

    [Fact]
    public void StartsConnecting()
    {
        var state = Model().State;
        Assert.Equal(ConnectionState.Starting, state.Connection);
        Assert.Equal(TrayState.Idle, state.TrayState);
        Assert.False(state.HubReachable);
    }

    [Fact]
    public async Task MissingFile_IsNotConfigured()
    {
        var model = Model();
        await model.RefreshAsync(Ct);

        Assert.Equal(ConnectionState.NotConfigured, model.State.Connection);
        Assert.Equal(TrayState.AgentNotRunning, model.State.TrayState);
        Assert.Equal(0, backend.DeviceCalls);
    }

    [Theory]
    [InlineData(BackendErrorKind.AgentUnreachable, ConnectionState.AgentUnreachable)]
    [InlineData(BackendErrorKind.Unauthorized, ConnectionState.Unauthorized)]
    [InlineData(BackendErrorKind.InvalidResponse, ConnectionState.AgentError)]
    [InlineData(BackendErrorKind.Server, ConnectionState.AgentError)]
    public async Task AgentProblems_ShowAgentNotRunning(BackendErrorKind kind, ConnectionState connection)
    {
        backend.Status = () => throw new BackendException(kind, "test");
        var model = Model();
        await model.RefreshAsync(Ct);

        Assert.Equal(connection, model.State.Connection);
        Assert.Equal(TrayState.AgentNotRunning, model.State.TrayState);
    }

    [Fact]
    public async Task Connected_LoadsDevicesAndJobs()
    {
        AgentRuns();
        var model = Model();
        var changes = 0;
        model.Changed += (_, _) => Interlocked.Increment(ref changes);

        await model.RefreshAsync(Ct);
        var state = model.State;

        Assert.Equal(ConnectionState.Connected, state.Connection);
        Assert.True(state.HubReachable);
        Assert.Equal(TrayState.Computing, state.TrayState);
        // macbook-pro only has the client role: it runs no jobs, so it is no device here, as in `pcn devices`.
        Assert.Equal(3, state.Devices.Count);
        Assert.Equal(6, state.Jobs.Count);
        Assert.Equal(Fixture.Now, state.LastHubUpdate);
        Assert.True(changes > 0);

        // This PC first, then by name.
        Assert.Equal(["desktop-pc", "vps", "workstation"], state.SortedDevices.Select(d => d.Name));
        // Active jobs, longest running first; then the queue.
        Assert.Equal(["j-abcdefghij", "j-shard00002"], state.RunningJobs.Select(j => j.Id));
        Assert.Equal(["j-queued0001"], state.QueuedJobs.Select(j => j.Id));
        // The job list is newest first.
        Assert.Equal("j-queued0001", state.Jobs[0].Id);
    }

    [Fact]
    public async Task HubUnreachable_FromStatus_KeepsTheLastLists()
    {
        AgentRuns();
        var model = Model();
        await model.RefreshAsync(Ct);

        var offline = Fixture.Status() with { HubReachable = false };
        backend.Status = () => offline;
        backend.DeviceCalls = 0;
        await model.RefreshAsync(Ct);

        Assert.Equal(TrayState.HubUnreachable, model.State.TrayState);
        Assert.Equal(0, backend.DeviceCalls); // hub routes are skipped
        Assert.Equal(3, model.State.Devices.Count); // last known state stays
        Assert.False(model.State.CanPause);
    }

    [Fact]
    public async Task HubUnreachable_FromAForwardedRoute()
    {
        AgentRuns();
        backend.Devices = () => throw new BackendException(BackendErrorKind.HubUnreachable, "502");
        var model = Model();
        await model.RefreshAsync(Ct);

        Assert.Equal(ConnectionState.Connected, model.State.Connection);
        Assert.False(model.State.HubReachable);
        Assert.Equal(TrayState.HubUnreachable, model.State.TrayState);

        // The hub is back: the next round shows the network again.
        backend.Devices = Fixture.Devices;
        await model.RefreshAsync(Ct);
        Assert.True(model.State.HubReachable);
        Assert.Equal(TrayState.Computing, model.State.TrayState);
    }

    [Fact]
    public async Task Recovers_WhenTheAgentComesBack()
    {
        backend.Status = () => throw new BackendException(BackendErrorKind.AgentUnreachable, "refused");
        var model = Model();
        await model.RefreshAsync(Ct);
        Assert.Equal(TrayState.AgentNotRunning, model.State.TrayState);

        AgentRuns(Fixture.IdleStatus() with { HubReachable = true });
        backend.Devices = () => [];
        backend.Jobs = () => [];
        await model.RefreshAsync(Ct);

        Assert.Equal(ConnectionState.Connected, model.State.Connection);
        Assert.Equal(TrayState.Paused, model.State.TrayState); // the idle fixture is paused "now"

        backend.Status = () => throw new BackendException(BackendErrorKind.NotConfigured, "gone", configProblem: ConfigProblem.Missing);
        await model.RefreshAsync(Ct);
        Assert.Equal(TrayState.AgentNotRunning, model.State.TrayState);
    }

    [Fact]
    public async Task TrayState_FollowsThisPc()
    {
        var model = Model();
        var idle = Fixture.IdleStatus() with { HubReachable = true, Paused = PauseMode.Off };
        AgentRuns(idle);
        backend.Devices = () => [];
        backend.Jobs = () => [];

        await model.RefreshAsync(Ct);
        Assert.Equal(TrayState.Idle, model.State.TrayState);

        backend.Status = () => idle with { Blocked = "gaming" };
        await model.RefreshAsync(Ct);
        Assert.Equal(TrayState.Blocked, model.State.TrayState);

        backend.Status = () => idle with { Blocked = "gaming", Paused = PauseMode.Now };
        await model.RefreshAsync(Ct);
        Assert.Equal(TrayState.Paused, model.State.TrayState);

        backend.Status = () => Fixture.Status() with { Paused = PauseMode.AfterJob };
        await model.RefreshAsync(Ct);
        Assert.Equal(TrayState.Computing, model.State.TrayState); // finishes its job first
    }

    [Fact]
    public async Task PauseMode_PrefersTheHubWhileReachable()
    {
        // The hub already knows "after-job", the agent learns it with its next heartbeat.
        AgentRuns();
        var model = Model();
        await model.RefreshAsync(Ct);
        Assert.Equal(PauseMode.AfterJob, model.State.Paused);

        backend.Status = () => Fixture.Status() with { HubReachable = false, Paused = PauseMode.Now };
        await model.RefreshAsync(Ct);
        Assert.Equal(PauseMode.Now, model.State.Paused);
    }

    [Fact]
    public async Task SetPause_ShowsTheChoiceAtOnceAndKeepsItWhenAccepted()
    {
        AgentRuns(Fixture.IdleStatus() with { HubReachable = true, Paused = PauseMode.Off });
        backend.Devices = () => [Fixture.Device("desktop-pc") with { Paused = PauseMode.Off, Running = [] }];
        backend.Jobs = () => [];
        var model = Model();
        await model.RefreshAsync(Ct);

        var answer = new TaskCompletionSource<Device?>();
        backend.Pause = (_, _) => answer.Task;
        var pausing = model.SetPauseAsync(PauseMode.Now, Ct);

        Assert.Equal(PauseMode.Now, model.State.Paused);
        Assert.Equal(ActionKind.Sending, model.State.PauseRequest.Kind);
        Assert.False(model.State.CanPause);

        answer.SetResult(Fixture.Device("desktop-pc") with { Paused = PauseMode.Now, Running = [] });
        await pausing;

        Assert.Equal([("desktop-pc", PauseMode.Now)], backend.PauseCalls);
        Assert.Equal(ActionKind.Done, model.State.PauseRequest.Kind);
        Assert.Null(model.State.PendingPause);
        Assert.Equal(PauseMode.Now, model.State.Paused);
        Assert.Equal(TrayState.Paused, model.State.TrayState);
    }

    [Fact]
    public async Task SetPause_FallsBackWhenRefused()
    {
        AgentRuns(Fixture.IdleStatus() with { HubReachable = true, Paused = PauseMode.Off });
        backend.Devices = () => [Fixture.Device("desktop-pc") with { Paused = PauseMode.Off, Running = [] }];
        backend.Pause = (_, _) => throw new BackendException(BackendErrorKind.Server, "409");
        var model = Model();
        await model.RefreshAsync(Ct);

        await model.SetPauseAsync(PauseMode.AfterJob, Ct);

        Assert.Equal(ActionKind.Failed, model.State.PauseRequest.Kind);
        Assert.Equal(PauseMode.Off, model.State.Paused);
    }

    [Fact]
    public async Task SetPause_NeedsTheHub()
    {
        AgentRuns(Fixture.IdleStatus());
        var model = Model();
        await model.RefreshAsync(Ct);

        await model.SetPauseAsync(PauseMode.Off, Ct);
        Assert.Empty(backend.PauseCalls);
    }

    [Fact]
    public async Task WakeCandidates_OnlyDevicesWithAWakeObjectAndNeverThisPc()
    {
        AgentRuns();
        var model = Model();
        await model.RefreshAsync(Ct);
        var state = model.State;

        // desktop-pc has "wake" but is this PC; vps has "wake": null; the MacBook has none.
        Assert.Equal(["workstation"], state.WakeCandidates.Select(d => d.Name));
        Assert.Equal("workstation", state.WakeTarget(null)!.Name);
        Assert.Equal("workstation", state.WakeTarget("not-there")!.Name);
        Assert.True(state.CanWake(state.WakeTarget(null), Fixture.Now));
    }

    [Fact]
    public void WakeTarget_PrefersTheChosenDevice()
    {
        var a = Fixture.Device("workstation") with { Name = "a-box" };
        var b = Fixture.Device("workstation") with { Name = "b-box" };
        var state = NetworkState.Initial with { Devices = [b, a] };
        Assert.Equal("a-box", state.WakeTarget(null)!.Name);
        Assert.Equal("b-box", state.WakeTarget("b-box")!.Name);
    }

    [Fact]
    public async Task Wake_SendsAndThenShowsWakingForAWhile()
    {
        AgentRuns();
        var model = Model();
        await model.RefreshAsync(Ct);

        await model.WakeAsync("workstation", Ct);

        Assert.Equal(["workstation"], backend.WakeCalls);
        Assert.True(model.State.IsWaking(time.GetUtcNow()));
        Assert.False(model.State.CanWake(model.State.WakeTarget(null), time.GetUtcNow()));
        time.Advance(NetworkState.WakingFor + TimeSpan.FromSeconds(1));
        Assert.False(model.State.IsWaking(time.GetUtcNow()));
    }

    [Fact]
    public async Task Wake_MissingRouteMarksTheFeatureUnavailable()
    {
        AgentRuns();
        backend.Wake = _ => throw BackendException.FromStatus(404, "404 page not found"u8.ToArray());
        var model = Model();
        await model.RefreshAsync(Ct);

        await model.WakeAsync("workstation", Ct);
        Assert.True(model.State.WakeUnavailable);

        await model.WakeAsync("workstation", Ct);
        Assert.Single(backend.WakeCalls);
    }

    [Fact]
    public async Task Wake_FailureIsShown()
    {
        AgentRuns();
        backend.Wake = _ => throw new BackendException(BackendErrorKind.Server, "no relay", status: 409, code: "no_relay");
        var model = Model();
        await model.RefreshAsync(Ct);

        await model.WakeAsync("workstation", Ct);
        Assert.Equal(ActionKind.Failed, model.State.WakeRequest.Kind);
        Assert.False(model.State.WakeUnavailable);
    }

    [Fact]
    public async Task JobFinished_FiresOnceForJobsThatEndWhileTheAppRuns()
    {
        var running = Fixture.Job("j-abcdefghij");
        var jobs = new List<Job> { running, Fixture.Job("j-zyxwvutsrq"), Fixture.Job("j-cancelled1") };
        AgentRuns(Fixture.Status() with { Running = [] });
        backend.Jobs = () => jobs.ToList();
        var model = Model();
        var finished = new List<Job>();
        model.JobFinished += (_, job) => finished.Add(job);

        await model.RefreshAsync(Ct);
        Assert.Empty(finished); // failed and cancelled before launch

        jobs[0] = running with { State = JobState.Succeeded, Finished = Fixture.Now };
        await model.RefreshAsync(Ct);
        await model.RefreshAsync(Ct);

        Assert.Equal("j-abcdefghij", Assert.Single(finished).Id);
    }

    [Fact]
    public async Task LiveUpdates_ApplyEventsAndReportFinishedJobs()
    {
        AgentRuns();
        var failedNow = Fixture.Job("j-abcdefghij") with { State = JobState.Failed, ExitCode = 1, Finished = Fixture.Now };
        var events = new[]
        {
            new HubEvent { Type = HubEvent.DeviceUpdated, Device = Fixture.Device("workstation") with { Online = true } },
            new HubEvent { Type = HubEvent.DeviceUpdated, Device = Fixture.Device("vps") with { Name = "homeassistant", Roles = ["observer"] } },
            new HubEvent { Type = HubEvent.JobUpdated, Job = failedNow },
            new HubEvent { Type = "something.new" },
        };
        var release = new TaskCompletionSource();
        backend.Live = ct => FakeBackend.Stream(events, ct, release.Task);
        var finished = new List<Job>();
        await using var model = Model();
        model.JobFinished += (_, job) => { lock (finished) finished.Add(job); };

        model.Start();
        // Both loops fetch once on start; a third fetch queues behind them, so nothing overwrites the events.
        await Wait.Until(() => model.State.IsLive && backend.JobCalls >= 2);
        await model.RefreshAsync(Ct);
        release.SetResult();

        await Wait.Until(() => { lock (finished) return finished.Count == 1; });
        await Wait.Until(() => model.State.Devices.Any(d => d.Name == "workstation" && d.Online));
        Assert.DoesNotContain(model.State.Devices, d => d.Name == "homeassistant");
        Assert.Equal(JobState.Failed, model.State.JobById("j-abcdefghij")!.State);

        await model.StopAsync();
        Assert.False(model.State.IsLive);
    }

    [Fact]
    public async Task LiveUpdates_KeepTheEstimatesUntilTheNextList()
    {
        AgentRuns();
        var queued = Fixture.Job("j-queued0001");
        // Job events carry neither estimates nor the reason a job waits.
        var events = new[]
        {
            new HubEvent { Type = HubEvent.JobUpdated, Job = queued with { Estimates = [], Waiting = null, Attempt = 1 } },
            new HubEvent { Type = HubEvent.JobUpdated, Job = Fixture.Job("j-shard00002") with { State = JobState.Failed, Estimates = [] } },
        };
        var release = new TaskCompletionSource();
        backend.Live = ct => FakeBackend.Stream(events, ct, release.Task);
        await using var model = Model();

        model.Start();
        await Wait.Until(() => model.State.IsLive && backend.JobCalls >= 2);
        await model.RefreshAsync(Ct);
        release.SetResult();
        await Wait.Until(() => model.State.JobById("j-shard00002")!.State == JobState.Failed);

        var kept = model.State.JobById("j-queued0001")!;
        Assert.Equal(1, kept.Attempt); // the event was applied
        Assert.Equal(queued.Estimates, kept.Estimates);
        Assert.Equal("no free slot", kept.Waiting);
        // A finished job keeps none.
        Assert.Empty(model.State.JobById("j-shard00002")!.Estimates);

        // The next list replaces them.
        backend.Jobs = () => [queued with { Estimates = [queued.Estimates[1]], Waiting = null }];
        await model.RefreshAsync(Ct);
        var replaced = model.State.JobById("j-queued0001")!;
        Assert.Equal(["workstation"], replaced.Estimates.Select(e => e.Device));
        Assert.Null(replaced.Waiting);
    }

    [Fact]
    public async Task Status_KeepsTheEstimatesOfThisPcsJobs()
    {
        AgentRuns();
        var model = Model();
        await model.RefreshAsync(Ct);
        var estimates = Fixture.Job("j-abcdefghij").Estimates;
        Assert.Equal(estimates, model.State.JobById("j-abcdefghij")!.Estimates);

        // Without the hub, the agent's status still reports the job, without estimates.
        Assert.Empty(Fixture.Status().Running[0].Estimates);
        backend.Status = () => Fixture.Status() with { HubReachable = false };
        await model.RefreshAsync(Ct);
        Assert.Equal(estimates, model.State.JobById("j-abcdefghij")!.Estimates);
    }

    [Fact]
    public async Task LiveUpdates_ReconnectWithGrowingDelays()
    {
        await using var model = Model();
        model.Start();

        await Wait.Until(() => backend.LiveCalls == 1 && model.State.Connection == ConnectionState.NotConfigured);
        await Task.Delay(50, Ct);
        Assert.Equal(1, backend.LiveCalls); // waits one second (fake time)

        time.Advance(TimeSpan.FromSeconds(1));
        await Wait.Until(() => backend.LiveCalls == 2);
        time.Advance(TimeSpan.FromSeconds(1));
        await Task.Delay(50, Ct);
        Assert.Equal(2, backend.LiveCalls); // now waits two seconds
    }

    [Fact]
    public async Task LiveUpdates_ReconnectAtOnceWhenTheAgentComesBack()
    {
        // A long reconnect delay, so only the recovery can explain a quick reconnect.
        await using var model = new NetworkModel(backend, new NetworkModelOptions { Time = time, Jitter = () => 10 });
        model.Start();
        await Wait.Until(() => backend.LiveCalls == 1 && model.State.Connection == ConnectionState.NotConfigured);
        await Task.Delay(50, Ct);

        AgentRuns();
        backend.Live = ct => FakeBackend.Stream([], ct);
        time.Advance(TimeSpan.FromSeconds(5)); // one poll interval, half the reconnect delay

        await Wait.Until(() => model.State.IsLive);
        Assert.Equal(2, backend.LiveCalls);
        Assert.Equal(TrayState.Computing, model.State.TrayState);
    }
}

public class BackoffTests
{
    [Fact]
    public void Delay_DoublesUpToThirtySeconds() =>
        Assert.Equal([1, 2, 4, 8, 16, 30, 30, 30], Enumerable.Range(0, 8).Select(i => Backoff.Delay(i).TotalSeconds));

    [Fact]
    public void Delay_HandlesOddAttempts()
    {
        Assert.Equal(TimeSpan.FromSeconds(1), Backoff.Delay(-3));
        Assert.Equal(TimeSpan.FromSeconds(30), Backoff.Delay(int.MaxValue));
    }

    [Fact]
    public void Reconnect_ResetsOnlyAfterAStableStream()
    {
        var now = Fixture.Now;
        var backoff = new ReconnectBackoff();
        Assert.Equal(1, backoff.NextDelay(now).TotalSeconds);
        Assert.Equal(2, backoff.NextDelay(now).TotalSeconds);

        // Opened and dropped at once: keeps growing.
        backoff.StreamOpened(now);
        Assert.Equal(4, backoff.NextDelay(now.AddSeconds(2)).TotalSeconds);

        // Open for longer than 30 seconds: starts over.
        backoff.StreamOpened(now);
        Assert.Equal(1, backoff.NextDelay(now.AddMinutes(5)).TotalSeconds);
        Assert.Equal(2, backoff.NextDelay(now.AddMinutes(5)).TotalSeconds);

        backoff.Reset();
        Assert.Equal(1, backoff.NextDelay(now).TotalSeconds);
    }
}
