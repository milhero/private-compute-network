namespace PCN.Core.Models;

/// <summary>
/// What the local agent reports about this PC. Served by <c>GET /v1/local/status</c>,
/// which answers even when the hub is unreachable.
/// </summary>
public sealed record LocalStatus
{
    /// <summary>Name of this PC in the network.</summary>
    public required string Device { get; init; }
    public string? AgentVersion { get; init; }
    /// <summary>The hub's address, as the agent uses it.</summary>
    public string? Hub { get; init; }
    public bool HubReachable { get; init; }
    /// <summary>Since when the hub answers; null while it does not.</summary>
    public DateTimeOffset? ConnectedSince { get; init; }
    public PauseMode Paused { get; init; }
    /// <summary>Why this PC takes no work right now, e.g. "gaming".</summary>
    public string? Blocked { get; init; }
    public Reason? BlockedReason { get; init; }
    public PowerSource Power { get; init; }
    /// <summary>Jobs running on this PC.</summary>
    public IReadOnlyList<Job> Running { get; init; } = [];
    public long CacheUsed { get; init; }
    public long CacheLimit { get; init; }
}

public enum PowerSource
{
    Unknown,
    Ac,
    Battery,
}
