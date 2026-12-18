using PCN.Core.Models;

namespace PCN.Core.State;

/// <summary>How well the app can talk to the local agent.</summary>
public enum ConnectionState
{
    /// <summary>No answer yet (only right after launch).</summary>
    Starting,
    /// <summary>local-api.json is missing or unusable: the agent is not set up or not running.</summary>
    NotConfigured,
    /// <summary>Nothing answers at the configured address: the agent is not running.</summary>
    AgentUnreachable,
    /// <summary>The agent rejected the token from local-api.json.</summary>
    Unauthorized,
    /// <summary>The agent answered with something unexpected.</summary>
    AgentError,
    /// <summary>The agent answers. Whether the hub is reachable is reported separately.</summary>
    Connected,
}

/// <summary>What the tray icon shows, from the point of view of this PC.</summary>
public enum TrayState
{
    Idle,
    Computing,
    Paused,
    /// <summary>Not taking jobs, e.g. while a game runs.</summary>
    Blocked,
    HubUnreachable,
    AgentNotRunning,
}

public static class TrayStates
{
    /// <summary>
    /// Problems come first, then what this PC is doing, then why it would not take work. A PC that
    /// is paused "after the current job" still shows computing until the job ends.
    /// </summary>
    public static TrayState Derive(ConnectionState connection, bool hubReachable, LocalStatus? thisDevice,
        PauseMode paused, bool runningOnThisDevice)
    {
        switch (connection)
        {
            case ConnectionState.Starting:
                return TrayState.Idle;
            case ConnectionState.NotConfigured or ConnectionState.AgentUnreachable
                or ConnectionState.Unauthorized or ConnectionState.AgentError:
                return TrayState.AgentNotRunning;
        }
        if (thisDevice is null) return TrayState.AgentNotRunning;
        if (!hubReachable) return TrayState.HubUnreachable;
        if (runningOnThisDevice || thisDevice.Running.Count > 0) return TrayState.Computing;
        if (paused.IsPaused()) return TrayState.Paused;
        if (thisDevice.Blocked is not null) return TrayState.Blocked;
        return TrayState.Idle;
    }
}

/// <summary>What a device in the list is doing, which decides the colour of its dot.</summary>
public enum DeviceActivity
{
    Idle,
    Computing,
    Paused,
    Blocked,
    Offline,
}

public static class DeviceActivities
{
    public static DeviceActivity Of(Device device)
    {
        if (!device.Online) return DeviceActivity.Offline;
        if (device.Running.Count > 0) return DeviceActivity.Computing;
        if (device.Paused.IsPaused()) return DeviceActivity.Paused;
        if (device.Blocked is not null) return DeviceActivity.Blocked;
        return DeviceActivity.Idle;
    }
}

/// <summary>Progress of a request the user started (pause, wake).</summary>
public enum ActionKind
{
    Idle,
    Sending,
    Done,
    Failed,
}

public readonly record struct ActionState(ActionKind Kind, DateTimeOffset At = default)
{
    public static readonly ActionState Idle = new(ActionKind.Idle);
    public static readonly ActionState Sending = new(ActionKind.Sending);
    public static readonly ActionState Failed = new(ActionKind.Failed);
    public static ActionState DoneAt(DateTimeOffset at) => new(ActionKind.Done, at);
}

/// <summary>Reconnect delays for the live stream: 1, 2, 4, ... seconds, capped at 30.</summary>
public static class Backoff
{
    public static TimeSpan Delay(int attempt, TimeSpan? baseDelay = null, TimeSpan? cap = null)
    {
        var first = baseDelay ?? TimeSpan.FromSeconds(1);
        var limit = cap ?? TimeSpan.FromSeconds(30);
        var exponent = Math.Clamp(attempt, 0, 16);
        var delay = first * Math.Pow(2, exponent);
        return delay < limit ? delay : limit;
    }
}

/// <summary>
/// Counts reconnect attempts. Only a stream that stayed open for a while resets the delay, so an
/// agent that accepts and drops at once is not hammered.
/// </summary>
public sealed class ReconnectBackoff
{
    public static readonly TimeSpan StableAfter = TimeSpan.FromSeconds(30);

    private int attempt;
    private DateTimeOffset? openedAt;

    public void StreamOpened(DateTimeOffset now) => openedAt = now;

    /// <summary>Forgets earlier failures, e.g. when the agent just came back.</summary>
    public void Reset()
    {
        attempt = 0;
        openedAt = null;
    }

    /// <summary>The delay before the next attempt, after the stream failed or dropped at <paramref name="now"/>.</summary>
    public TimeSpan NextDelay(DateTimeOffset now)
    {
        if (openedAt is { } opened && now - opened > StableAfter) attempt = 0;
        openedAt = null;
        return Backoff.Delay(attempt++);
    }
}
