using PCN.Core.LocalApi;
using PCN.Core.Models;

namespace PCN.Core.State;

public sealed record NetworkModelOptions
{
    /// <summary>Status, devices and jobs are fetched this often, whether or not the live stream is up.</summary>
    public TimeSpan PollInterval { get; init; } = TimeSpan.FromSeconds(5);
    public TimeProvider Time { get; init; } = TimeProvider.System;
    /// <summary>Spreads reconnect delays a little (0.8 to 1.2 by default); tests pass a constant.</summary>
    public Func<double> Jitter { get; init; } = () => 0.8 + Random.Shared.NextDouble() * 0.4;
    /// <summary>Asked each time there is no agent on this PC.</summary>
    public Func<SetupState> Setup { get; init; } = () => SetupState.Unavailable;
}

/// <summary>
/// The app's view of the network. It polls the local agent every few seconds, listens to the live
/// event stream in parallel (reconnecting with increasing delays), and turns every failure into a
/// state the window can show instead of an error message.
/// <para>
/// The current picture is <see cref="State"/>, an immutable snapshot. <see cref="Changed"/> and
/// <see cref="JobFinished"/> are raised on background threads; the UI marshals them itself.
/// </para>
/// </summary>
public sealed class NetworkModel : IAsyncDisposable
{
    private readonly IBackend backend;
    private readonly NetworkModelOptions options;
    private readonly Lock gate = new();
    private readonly SemaphoreSlim refreshGate = new(1, 1);
    private readonly SemaphoreSlim reconnectNow = new(0, 1);
    private readonly JobOutcomeTracker tracker;
    private NetworkState state = NetworkState.Initial;
    private CancellationTokenSource? lifetime;
    private Task[] loops = [];

    public NetworkModel(IBackend backend, NetworkModelOptions? options = null)
    {
        this.backend = backend;
        this.options = options ?? new NetworkModelOptions();
        tracker = new JobOutcomeTracker(this.options.Time.GetUtcNow());
    }

    public NetworkState State
    {
        get
        {
            lock (gate) return state;
        }
    }

    /// <summary>Raised after every change of <see cref="State"/>, on a background thread.</summary>
    public event EventHandler? Changed;

    /// <summary>Raised once for every job that finished or failed while the app was running.</summary>
    public event EventHandler<Job>? JobFinished;

    private DateTimeOffset Now => options.Time.GetUtcNow();

    // MARK: Lifecycle

    /// <summary>Starts polling and the live stream. Calling it again does nothing.</summary>
    public void Start()
    {
        if (lifetime is not null) return;
        lifetime = new CancellationTokenSource();
        var token = lifetime.Token;
        loops = [Task.Run(() => PollLoopAsync(token)), Task.Run(() => LiveLoopAsync(token))];
    }

    public async Task StopAsync()
    {
        if (lifetime is null) return;
        await lifetime.CancelAsync().ConfigureAwait(false);
        try
        {
            await Task.WhenAll(loops).ConfigureAwait(false);
        }
        catch (OperationCanceledException)
        {
        }
        lifetime.Dispose();
        lifetime = null;
        loops = [];
        Mutate(s => s.IsLive ? s with { IsLive = false } : s);
    }

    public async ValueTask DisposeAsync() => await StopAsync().ConfigureAwait(false);

    private async Task PollLoopAsync(CancellationToken token)
    {
        while (!token.IsCancellationRequested)
        {
            try
            {
                await RefreshAsync(token).ConfigureAwait(false);
                await Task.Delay(options.PollInterval, options.Time, token).ConfigureAwait(false);
            }
            catch (OperationCanceledException) when (token.IsCancellationRequested)
            {
                return;
            }
        }
    }

    private async Task LiveLoopAsync(CancellationToken token)
    {
        var backoff = new ReconnectBackoff();
        while (!token.IsCancellationRequested)
        {
            try
            {
                await foreach (var update in backend.GetLiveUpdatesAsync(token).ConfigureAwait(false))
                {
                    if (update.Event is { } hubEvent)
                    {
                        Apply(hubEvent);
                        continue;
                    }
                    backoff.StreamOpened(Now);
                    Mutate(s => s with { IsLive = true });
                    // Catch up on anything missed while the stream was down.
                    await RefreshAsync(token).ConfigureAwait(false);
                }
            }
            catch (OperationCanceledException) when (token.IsCancellationRequested)
            {
                break;
            }
            catch (Exception)
            {
                // Expected while the agent or the hub is down; the poll loop reports the state.
            }

            Mutate(s => s.IsLive ? s with { IsLive = false } : s);
            var delay = backoff.NextDelay(Now) * options.Jitter();
            try
            {
                if (await WaitBeforeReconnectAsync(delay, token).ConfigureAwait(false)) backoff.Reset();
            }
            catch (OperationCanceledException)
            {
                break;
            }
        }
    }

    /// <summary>Waits for the delay, or less when the agent or hub just came back. Returns true in the latter case.</summary>
    private async Task<bool> WaitBeforeReconnectAsync(TimeSpan delay, CancellationToken token)
    {
        using var wait = CancellationTokenSource.CreateLinkedTokenSource(token);
        var timer = Task.Delay(delay, options.Time, wait.Token);
        var kick = reconnectNow.WaitAsync(wait.Token);
        var first = await Task.WhenAny(timer, kick).ConfigureAwait(false);
        await wait.CancelAsync().ConfigureAwait(false);
        token.ThrowIfCancellationRequested();
        if (first == kick) return true;
        // The kick may have been granted in the same moment; it is spent either way.
        try
        {
            await kick.ConfigureAwait(false);
        }
        catch (OperationCanceledException)
        {
        }
        return false;
    }

    private void KickReconnect()
    {
        if (State.IsLive) return;
        try
        {
            reconnectNow.Release();
        }
        catch (SemaphoreFullException)
        {
            // A reconnect is already due.
        }
    }

    // MARK: Fetching

    /// <summary>Fetches status, devices and jobs once.</summary>
    public async Task RefreshAsync(CancellationToken cancellationToken = default)
    {
        await refreshGate.WaitAsync(cancellationToken).ConfigureAwait(false);
        try
        {
            await RefreshCoreAsync(cancellationToken).ConfigureAwait(false);
        }
        finally
        {
            refreshGate.Release();
        }
    }

    private async Task RefreshCoreAsync(CancellationToken cancellationToken)
    {
        LocalStatus status;
        try
        {
            status = await backend.GetStatusAsync(cancellationToken).ConfigureAwait(false);
        }
        catch (OperationCanceledException) when (cancellationToken.IsCancellationRequested)
        {
            throw;
        }
        catch (Exception e)
        {
            var connection = ConnectionFor(e);
            var setup = connection == ConnectionState.NotConfigured ? options.Setup() : SetupState.Unavailable;
            Mutate(s => s.Connection == connection && s.Setup == setup ? s : s with { Connection = connection, Setup = setup });
            return;
        }

        var before = State;
        Mutate((s, finished) =>
        {
            var next = s with { Connection = ConnectionState.Connected, ThisDevice = status, HubFailedSinceStatus = false };
            // This PC's own jobs come with the status, so they stay current even without the hub.
            foreach (var job in status.Running) next = UpsertJob(next, job, finished);
            return next;
        });
        if (before.Connection != ConnectionState.Connected || (!before.HubReachable && State.HubReachable))
            KickReconnect();

        if (!status.HubReachable) return;
        try
        {
            var devicesTask = backend.GetDevicesAsync(cancellationToken);
            var jobsTask = backend.GetJobsAsync(cancellationToken);
            await Task.WhenAll(devicesTask, jobsTask).ConfigureAwait(false);
            var (devices, jobs) = (devicesTask.Result, jobsTask.Result);
            var now = Now;
            Mutate((s, finished) => ReplaceLists(s, devices, jobs, status.Running, now, finished));
        }
        catch (BackendException e) when (e.Kind == BackendErrorKind.HubUnreachable)
        {
            Mutate(s => s with { HubFailedSinceStatus = true });
        }
        catch (BackendException)
        {
            // Keep the last known lists; the next poll tries again.
        }
    }

    private static ConnectionState ConnectionFor(Exception e) => e switch
    {
        BackendException { Kind: BackendErrorKind.NotConfigured } => ConnectionState.NotConfigured,
        BackendException { Kind: BackendErrorKind.AgentUnreachable } => ConnectionState.AgentUnreachable,
        BackendException { Kind: BackendErrorKind.Unauthorized } => ConnectionState.Unauthorized,
        _ => ConnectionState.AgentError,
    };

    // MARK: Merging

    private void Apply(HubEvent hubEvent)
    {
        switch (hubEvent.Type)
        {
            case HubEvent.DeviceUpdated when hubEvent.Device is { } device:
                Mutate(s => UpsertDevice(s, device));
                break;
            case HubEvent.JobUpdated when hubEvent.Job is { } job:
                Mutate((s, finished) => UpsertJob(s, job, finished));
                break;
        }
    }

    private static NetworkState UpsertDevice(NetworkState s, Device device)
    {
        if (!device.RunsJobs) return s;
        var devices = s.Devices.ToList();
        var index = devices.FindIndex(d => d.Name == device.Name);
        if (index >= 0) devices[index] = device;
        else devices.Add(device);
        return s with { Devices = devices };
    }

    private NetworkState UpsertJob(NetworkState s, Job job, List<Job> finished)
    {
        var jobs = s.Jobs.ToList();
        var index = jobs.FindIndex(j => j.Id == job.Id);
        if (index >= 0)
        {
            job = KeepEstimates(job, jobs[index]);
            jobs[index] = job;
        }
        else
        {
            jobs.Add(job);
            SortNewestFirst(jobs);
        }
        Report(job, finished);
        return s with { Jobs = jobs };
    }

    private NetworkState ReplaceLists(NetworkState s, IReadOnlyList<Device> devices, IReadOnlyList<Job> list,
        IReadOnlyList<Job> running, DateTimeOffset now, List<Job> finished)
    {
        var merged = list.ToList();
        // The status is fresher for this PC's jobs than the list, which may lag a moment behind.
        foreach (var job in running)
        {
            if (!merged.Exists(j => j.Id == job.Id)) merged.Add(KeepEstimates(job, s.JobById(job.Id)));
        }
        SortNewestFirst(merged);
        foreach (var job in merged) Report(job, finished);
        tracker.Prune(merged.Select(j => j.Id).ToHashSet());
        return s with { Devices = devices.Where(d => d.RunsJobs).ToList(), Jobs = merged, LastHubUpdate = now };
    }

    /// <summary>
    /// Only the hub's job list carries estimates and the reason a job waits; job events and the
    /// agent's status do not. A job that has not finished keeps those of the copy already known
    /// until the next job list replaces them.
    /// </summary>
    private static Job KeepEstimates(Job incoming, Job? known)
    {
        if (known is null || incoming.State.IsTerminal() || incoming.Estimates.Count > 0) return incoming;
        return incoming with
        {
            Estimates = known.Estimates,
            Waiting = incoming.Waiting ?? known.Waiting,
            WaitingReason = incoming.WaitingReason ?? (incoming.Waiting is null ? known.WaitingReason : null),
            WaitingDevice = incoming.WaitingDevice ?? (incoming.Waiting is null ? known.WaitingDevice : null),
            Ends = incoming.Ends ?? (incoming.Started == known.Started ? known.Ends : null),
            EndsLate = incoming.EndsLate ?? (incoming.Started == known.Started ? known.EndsLate : null),
            Needs = incoming.Needs ?? known.Needs,
        };
    }

    private static void SortNewestFirst(List<Job> jobs) =>
        jobs.Sort((a, b) => (b.Created ?? DateTimeOffset.MinValue).CompareTo(a.Created ?? DateTimeOffset.MinValue));

    /// <summary>Called under the lock, from inside a mutation.</summary>
    private void Report(Job job, List<Job> finished)
    {
        if (tracker.Observe(job)) finished.Add(job);
    }

    private void Mutate(Func<NetworkState, NetworkState> change) => Mutate((s, _) => change(s));

    /// <summary>Replaces the state under the lock, then raises the events outside it.</summary>
    private void Mutate(Func<NetworkState, List<Job>, NetworkState> change)
    {
        var finished = new List<Job>();
        bool changed;
        lock (gate)
        {
            var next = change(state, finished);
            changed = !ReferenceEquals(next, state);
            state = next;
        }
        if (changed) Changed?.Invoke(this, EventArgs.Empty);
        foreach (var job in finished) JobFinished?.Invoke(this, job);
    }

    // MARK: Actions

    /// <summary>Pauses or resumes this PC. Shows the new mode at once and drops it if the hub refuses.</summary>
    public async Task SetPauseAsync(PauseMode mode, CancellationToken cancellationToken = default)
    {
        var current = State;
        if (!current.CanPause || current.ThisDeviceName is not { } name) return;
        Mutate(s => s with { PendingPause = mode, PauseRequest = ActionState.Sending });
        try
        {
            var device = await backend.SetPauseAsync(name, mode, cancellationToken).ConfigureAwait(false);
            var now = Now;
            Mutate(s =>
            {
                var next = s with { PendingPause = null, PauseRequest = ActionState.DoneAt(now) };
                // Without the device in the answer, show the accepted mode until the next poll says otherwise.
                device ??= next.ThisDeviceEntry is { } entry ? entry with { Paused = mode } : null;
                if (device is not null) next = UpsertDevice(next, device);
                if (next.ThisDevice is { } me) next = next with { ThisDevice = me with { Paused = mode } };
                return next;
            });
        }
        catch (BackendException)
        {
            Mutate(s => s with { PendingPause = null, PauseRequest = ActionState.Failed });
        }
        catch (OperationCanceledException)
        {
            Mutate(s => s with { PendingPause = null, PauseRequest = ActionState.Idle });
            throw;
        }
    }

    /// <summary>
    /// Asks the hub to wake a device. A route the agent does not know marks the feature unavailable
    /// for this session.
    /// </summary>
    public async Task WakeAsync(string device, CancellationToken cancellationToken = default)
    {
        var current = State;
        if (!current.HubReachable || current.WakeUnavailable || current.WakeRequest.Kind == ActionKind.Sending) return;
        Mutate(s => s with { WakeRequest = ActionState.Sending });
        try
        {
            await backend.WakeAsync(device, cancellationToken).ConfigureAwait(false);
            var now = Now;
            Mutate(s => s with { WakeRequest = ActionState.DoneAt(now) });
        }
        catch (BackendException e) when (e is { Kind: BackendErrorKind.Unavailable, Code: null })
        {
            // A plain 404/405/501 without an API error: the agent has no such route.
            Mutate(s => s with { WakeUnavailable = true, WakeRequest = ActionState.Idle });
        }
        catch (BackendException)
        {
            Mutate(s => s with { WakeRequest = ActionState.Failed });
        }
        catch (OperationCanceledException)
        {
            Mutate(s => s with { WakeRequest = ActionState.Idle });
            throw;
        }
    }
}
