namespace PCN.Core.Models;

/// <summary>A registered machine. Mirrors <c>api.Device</c>; only the fields the app shows are kept.</summary>
public sealed record Device
{
    public required string Name { get; init; }
    /// <summary>The roles of its certificate; empty when the hub sent none.</summary>
    public IReadOnlyList<string> Roles { get; init; } = [];
    public IReadOnlyList<string> Tags { get; init; } = [];
    /// <summary>The only projects whose jobs it takes; empty means all.</summary>
    public IReadOnlyList<string> Projects { get; init; } = [];
    public string Os { get; init; } = "";
    public string Arch { get; init; } = "";
    public bool Online { get; init; }
    public PauseMode Paused { get; init; }
    /// <summary>Why the device takes no work right now, e.g. "gaming" or "on battery".</summary>
    public string? Blocked { get; init; }
    /// <summary>The same as a code the app translates; null from hubs without codes.</summary>
    public Reason? BlockedReason { get; init; }
    /// <summary>
    /// It computes until a time although something pauses it. Meanwhile <see cref="Paused"/> is off:
    /// it says what holds now, and <see cref="Models.Extension.Then"/> what comes after.
    /// </summary>
    public Extension? Extension { get; init; }
    /// <summary>When a device that is full will likely take another job; null while it has room.</summary>
    public DateTimeOffset? BusyUntil { get; init; }
    public DeviceLimits Limits { get; init; } = DeviceLimits.None;
    public DeviceLoad Load { get; init; } = DeviceLoad.None;
    /// <summary>IDs of the jobs running on the device.</summary>
    public IReadOnlyList<string> Running { get; init; } = [];
    public string? Version { get; init; }
    public DateTimeOffset? LastSeen { get; init; }
    /// <summary>The hub knows how to wake this device: its JSON has a non-null "wake" object.</summary>
    public bool Wakeable { get; init; }
    /// <summary>The hub wakes the device by itself when a job needs it.</summary>
    public bool AutoWake { get; init; }

    /// <summary>The exception that holds at that time, or null.</summary>
    public Extension? ExtensionAt(DateTimeOffset now) => Extension is { } e && now < e.Until ? e : null;

    public bool IsVps => Tags.Contains("vps");

    /// <summary>
    /// A machine that runs jobs. Identities without the agent role (a command line, Home Assistant)
    /// are not shown as devices.
    /// </summary>
    public bool RunsJobs => Roles.Count == 0 || Roles.Contains("agent");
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
    /// <summary>The load of the graphics card; null when the device cannot tell.</summary>
    public double? GpuPercent { get; init; }

    /// <summary>
    /// The busier of processor and graphics. A device is as slow as its fullest part, so the two
    /// are never averaged: with a full GPU windows stutter however idle the processor is.
    /// </summary>
    public (double Percent, bool IsGpu) Busiest => GpuPercent is { } gpu && gpu > CpuPercent ? (gpu, true) : (CpuPercent, false);

    public int Cores { get; init; }
    public double? CpuTemperature { get; init; }
    public double? GpuTemperature { get; init; }
    public double? GpuWatts { get; init; }
    /// <summary>The memory of the PC around a WSL agent; 0 when the agent runs on the machine itself.</summary>
    public long HostMemFree { get; init; }
    public long HostMemTotal { get; init; }

    /// <summary>The memory of the whole machine, not only of its WSL part.</summary>
    public (long Free, long Total) Memory => HostMemTotal > 0 ? (HostMemFree, HostMemTotal) : (MemFree, MemTotal);

    public long MemFree { get; init; }
    public long MemTotal { get; init; }
    public long DiskFree { get; init; }
    public long CacheUsed { get; init; }
    /// <summary>What each running job uses right now, by job ID; empty from older agents.</summary>
    public IReadOnlyDictionary<string, JobUsage> Jobs { get; init; } = new Dictionary<string, JobUsage>();
}

/// <summary>What one job's containers use right now and may use at most. Mirrors <c>api.JobUsage</c>.</summary>
public sealed record JobUsage
{
    /// <summary>In cores: 2.5 means two and a half cores are busy.</summary>
    public double Cpus { get; init; }
    public long Memory { get; init; }
    /// <summary>0 when the agent sent no limit.</summary>
    public double CpuLimit { get; init; }
    public long MemoryLimit { get; init; }
}
