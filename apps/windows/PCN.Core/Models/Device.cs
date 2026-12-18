namespace PCN.Core.Models;

/// <summary>A registered machine. Mirrors <c>api.Device</c>; only the fields the app shows are kept.</summary>
public sealed record Device
{
    public required string Name { get; init; }
    public IReadOnlyList<string> Tags { get; init; } = [];
    public string Os { get; init; } = "";
    public string Arch { get; init; } = "";
    public bool Online { get; init; }
    public PauseMode Paused { get; init; }
    /// <summary>Why the device takes no work right now, e.g. "gaming" or "on battery".</summary>
    public string? Blocked { get; init; }
    public DeviceLimits Limits { get; init; } = DeviceLimits.None;
    public DeviceLoad Load { get; init; } = DeviceLoad.None;
    /// <summary>IDs of the jobs running on the device.</summary>
    public IReadOnlyList<string> Running { get; init; } = [];
    public string? Version { get; init; }
    public DateTimeOffset? LastSeen { get; init; }
    /// <summary>The hub knows how to wake this device: its JSON has a non-null "wake" object.</summary>
    public bool Wakeable { get; init; }

    public bool IsVps => Tags.Contains("vps");
}

public sealed record DeviceLimits
{
    public static readonly DeviceLimits None = new();

    public int MaxJobs { get; init; }
    public double Cpus { get; init; }
    public long Memory { get; init; }
    public bool Gpu { get; init; }
}

public sealed record DeviceLoad
{
    public static readonly DeviceLoad None = new();

    public double CpuPercent { get; init; }
    public long MemFree { get; init; }
    public long MemTotal { get; init; }
    public long DiskFree { get; init; }
    public long CacheUsed { get; init; }
}
