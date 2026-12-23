namespace PCN.Core.Models;

/// <summary>A submitted job and its current state. Mirrors <c>api.Job</c>; only the fields the app shows are kept.</summary>
public sealed record Job
{
    public required string Id { get; init; }
    public JobSpec Spec { get; init; } = JobSpec.Empty;
    public JobState State { get; init; }
    public string? Device { get; init; }
    public int Attempt { get; init; }
    public string? SubmittedBy { get; init; }
    public string? Commit { get; init; }
    public bool Dirty { get; init; }
    public int? ExitCode { get; init; }
    public string? Error { get; init; }
    /// <summary>The CLI ran the job locally while the hub was unreachable.</summary>
    public bool Local { get; init; }
    /// <summary>The job whose result this one took instead of running, so it has no device; null when it ran.</summary>
    public string? Reused { get; init; }
    /// <summary>The run time the hub expected when it assigned the job; null when it sent none.</summary>
    public TimeSpan? Forecast { get; init; }
    /// <summary>Why a queued job has no device yet, e.g. "too little memory"; null when the hub sent none.</summary>
    public string? Waiting { get; init; }
    /// <summary>The same as a code the app translates; null from hubs without codes.</summary>
    public Reason? WaitingReason { get; init; }
    /// <summary>How long the job's command ran (the run phase only), once it finished.</summary>
    public TimeSpan? RunTime { get; init; }
    /// <summary>
    /// For a job that has not finished: when it would be done on each device, best first, as if it
    /// started there now. Only the job list carries it; job events do not.
    /// </summary>
    public IReadOnlyList<DeviceEstimate> Estimates { get; init; } = [];
    /// <summary>
    /// What the hub expected of every device when it assigned the job; it stays with a finished job.
    /// Empty before that and from older hubs.
    /// </summary>
    public IReadOnlyList<DeviceEstimate> Comparison { get; init; } = [];
    public DateTimeOffset? Created { get; init; }
    public DateTimeOffset? Started { get; init; }
    public DateTimeOffset? Finished { get; init; }

    /// <summary>Time since the job started, or null before it started and when it never ran.</summary>
    public TimeSpan? Elapsed(DateTimeOffset now)
    {
        if (Started is not { } started || Reused is not null) return null;
        var elapsed = (Finished ?? now) - started;
        return elapsed < TimeSpan.Zero ? TimeSpan.Zero : elapsed;
    }

    /// <summary>
    /// Expected time left, from the forecast. Null without a forecast, before the start,
    /// and once the job runs longer than forecast (then "left" would be a guess).
    /// </summary>
    public TimeSpan? Remaining(DateTimeOffset now)
    {
        if (Forecast is not { } forecast || Elapsed(now) is not { } elapsed) return null;
        var left = forecast - elapsed;
        return left > TimeSpan.Zero ? left : null;
    }

    /// <summary>The job started and has run at least as long as forecast.</summary>
    public bool PastForecast(DateTimeOffset now) =>
        Forecast is { } forecast && Elapsed(now) is { } elapsed && elapsed >= forecast;
}

/// <summary>
/// When an open job would be done on one device, as if it started there now. Mirrors
/// <c>api.DeviceEstimate</c>; only the fields the app shows are kept.
/// </summary>
public sealed record DeviceEstimate
{
    public required string Device { get; init; }
    /// <summary>The device can run the job at all.</summary>
    public bool Eligible { get; init; }
    /// <summary>Why an ineligible device is left out, e.g. "offline" or "too few CPUs".</summary>
    public string? Reason { get; init; }
    public Reason? ReasonCode { get; init; }
    /// <summary>What the run time is based on, e.g. "5 runs here".</summary>
    public string? Basis { get; init; }
    public Reason? BasisCode { get; init; }
    /// <summary>The expected run phase there, without waiting, waking and transfers.</summary>
    public TimeSpan? Run { get; init; }
    /// <summary>The device could take the job but has no free slot right now.</summary>
    public bool Busy { get; init; }
    /// <summary>How long the job would wait for a free slot; null when it would not wait.</summary>
    public TimeSpan? Wait { get; init; }
    /// <summary>How long the device needs to wake up; null when it is awake.</summary>
    public TimeSpan? Wake { get; init; }
    /// <summary>Total time until done there: waiting, waking, transfers and the run.</summary>
    public TimeSpan? Finish { get; init; }
}

/// <summary>The job declaration as written in .pcn.yml, after defaults.</summary>
public sealed record JobSpec
{
    public static readonly JobSpec Empty = new();

    public string Project { get; init; } = "";
    public string Name { get; init; } = "";
    /// <summary>"test", "build" or "video".</summary>
    public string Kind { get; init; } = "";
    public string Toolbox { get; init; } = "";
    /// <summary>Hard limit; null when the hub sent none.</summary>
    public TimeSpan? Timeout { get; init; }
    public double Cpus { get; init; }
    public long Memory { get; init; }
    public bool Gpu { get; init; }
    /// <summary>Number of parts of a split job; 0 or 1 when not split.</summary>
    public int Shards { get; init; }
    /// <summary>The part this job runs, 1..Shards.</summary>
    public int Shard { get; init; }

    /// <summary>The job name, with the part for a split job ("api 2/4"), like <c>JobSpec.Label</c> in Go.</summary>
    public string Label => Shards > 1 && Shard > 0 ? $"{Name} {Shard}/{Shards}" : Name;
}
