namespace PCN.Core.Models;

/// <summary>One message of the live stream (<c>GET /v1/events</c>). Mirrors <c>api.Event</c>.</summary>
public sealed record HubEvent
{
    public const string DeviceUpdated = "device.updated";
    public const string JobUpdated = "job.updated";

    /// <summary>The event type, e.g. "device.updated". Types this app does not know are ignored.</summary>
    public string Type { get; init; } = "";
    public DateTimeOffset? At { get; init; }
    public Device? Device { get; init; }
    public Job? Job { get; init; }
}

/// <summary>The body of every non-2xx response. Mirrors <c>api.APIError</c>.</summary>
public sealed record ApiError(string Code, string Message)
{
    /// <summary>A message per refused field, for a settings change the agent turned down.</summary>
    public IReadOnlyDictionary<string, string> Fields { get; init; } = new Dictionary<string, string>();

    /// <summary>Why the hub refused, as a code the app can say in its own language; null when it gave none.</summary>
    public Reason? Reason { get; init; }

    public const string HubUnreachableCode = "hub_unreachable";
}
