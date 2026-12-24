using System.Globalization;
using PCN.Core.Models;

namespace PCN.Core.State;

/// <summary>
/// One consistent picture of the network as seen from this PC. Immutable: the model replaces it
/// as a whole, and the window renders from it.
/// </summary>
public sealed record NetworkState
{
    public static readonly NetworkState Initial = new();

    /// <summary>A sent wake signal counts as "waking" for this long; a PC usually needs a minute or so.</summary>
    public static readonly TimeSpan WakingFor = TimeSpan.FromSeconds(90);

    private static readonly StringComparer NameOrder =
        StringComparer.Create(CultureInfo.InvariantCulture, CompareOptions.IgnoreCase | CompareOptions.NumericOrdering);

    public ConnectionState Connection { get; init; } = ConnectionState.Starting;
    /// <summary>What can be done while the connection is <see cref="ConnectionState.NotConfigured"/>.</summary>
    public SetupState Setup { get; init; } = SetupState.Unavailable;
    /// <summary>This PC is in no network yet, and the app can change that.</summary>
    public bool OffersSetup => Connection == ConnectionState.NotConfigured && Setup == SetupState.Ready;
    /// <summary>What the local agent reports about this PC; null until it answered once.</summary>
    public LocalStatus? ThisDevice { get; init; }
    public IReadOnlyList<Device> Devices { get; init; } = [];
    /// <summary>All known jobs, newest first.</summary>
    public IReadOnlyList<Job> Jobs { get; init; } = [];
    /// <summary>When devices and jobs were last fetched from the hub.</summary>
    public DateTimeOffset? LastHubUpdate { get; init; }
    /// <summary>The live event stream is connected.</summary>
    public bool IsLive { get; init; }

    public ActionState PauseRequest { get; init; } = ActionState.Idle;
    /// <summary>The mode being sent to the hub right now; shown at once, dropped if the hub refuses.</summary>
    public PauseMode? PendingPause { get; init; }
    public ActionState WakeRequest { get; init; } = ActionState.Idle;
    /// <summary>The agent does not offer the wake route.</summary>
    public bool WakeUnavailable { get; init; }

    /// <summary>A forwarded hub route answered <c>hub_unreachable</c> although the last status said otherwise.</summary>
    internal bool HubFailedSinceStatus { get; init; }

    // MARK: Derived

    public bool HubReachable =>
        Connection == ConnectionState.Connected && ThisDevice?.HubReachable == true && !HubFailedSinceStatus;

    public string? ThisDeviceName => ThisDevice?.Device is { Length: > 0 } name ? name : null;

    /// <summary>This PC's entry in the hub's device list.</summary>
    public Device? ThisDeviceEntry => ThisDeviceName is { } name ? Devices.FirstOrDefault(d => d.Name == name) : null;

    /// <summary>
    /// This PC's pause mode. Pausing is a hub setting, so the hub's device list is the freshest
    /// source while it is reachable; the agent learns of a change only with its next heartbeat.
    /// </summary>
    public PauseMode Paused =>
        PendingPause ?? (HubReachable ? ThisDeviceEntry?.Paused : null) ?? ThisDevice?.Paused ?? PauseMode.Off;

    public TrayState TrayState => TrayStates.Derive(
        Connection, HubReachable, ThisDevice, Paused,
        runningOnThisDevice: HubReachable && ThisDeviceEntry is { Running.Count: > 0 });

    /// <summary>This PC first, then the others by name.</summary>
    public IReadOnlyList<Device> SortedDevices
    {
        get
        {
            var me = ThisDeviceName;
            return Devices
                .OrderBy(d => d.Name == me ? 0 : 1)
                .ThenBy(d => d.Name, NameOrder)
                .ToList();
        }
    }

    /// <summary>Jobs occupying a device, longest running first.</summary>
    public IReadOnlyList<Job> RunningJobs => Jobs
        .Where(j => j.State.IsActive())
        .OrderBy(j => j.Started ?? j.Created ?? DateTimeOffset.MaxValue)
        .ToList();

    /// <summary>Waiting jobs, next in line first: those a person put first, then the oldest.</summary>
    public IReadOnlyList<Job> QueuedJobs => Jobs
        .Where(j => j.State == JobState.Queued)
        .OrderBy(j => j.Placement is { First: true } ? 0 : 1)
        .ThenBy(j => j.Created ?? DateTimeOffset.MaxValue)
        .ToList();

    public Job? JobById(string id) => Jobs.FirstOrDefault(j => j.Id == id);

    /// <summary>Devices "Wake" can target: those the hub knows how to wake, never this PC itself.</summary>
    public IReadOnlyList<Device> WakeCandidates
    {
        get
        {
            var me = ThisDeviceName;
            return SortedDevices.Where(d => d.Wakeable && d.Name != me).ToList();
        }
    }

    /// <summary>The device "Wake" acts on: the preferred one when it is a candidate, else the first candidate.</summary>
    public Device? WakeTarget(string? preferred)
    {
        var candidates = WakeCandidates;
        return candidates.FirstOrDefault(d => d.Name == preferred) ?? candidates.FirstOrDefault();
    }

    /// <summary>Pausing is a hub operation; without the hub the switch cannot do anything.</summary>
    public bool CanPause => HubReachable && ThisDeviceName is not null && PauseRequest.Kind != ActionKind.Sending;

    /// <summary>A wake signal went out recently; the device usually needs a minute to come up.</summary>
    public bool IsWaking(DateTimeOffset now) =>
        WakeRequest.Kind == ActionKind.Done && now - WakeRequest.At < WakingFor;

    public bool CanWake(Device? target, DateTimeOffset now) =>
        target is { Online: false } && HubReachable && !WakeUnavailable
        && WakeRequest.Kind != ActionKind.Sending && !IsWaking(now);
}
