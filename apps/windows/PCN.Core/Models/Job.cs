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
    /// <summary>The device the reason is about, which will likely take the job; null when it holds for all.</summary>
    public string? WaitingDevice { get; init; }
    /// <summary>
    /// When a job that runs will likely be done, and at the latest in nine of ten cases; null from older hubs.
    /// Like the estimates only the job list carries them.
    /// </summary>
    public DateTimeOffset? Ends { get; init; }
    public DateTimeOffset? EndsLate { get; init; }
    /// <summary>What the hub plans with instead of what the job asks for; null while no run has shown it.</summary>
    public JobNeeds? Needs { get; init; }
    /// <summary>What a person decided about where and when it runs; null while the hub decides.</summary>
    public Placement? Placement { get; init; }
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

    /// <summary>The forecast for the device that runs the job, as things are there now; null when it has none.</summary>
    public DeviceEstimate? OwnEstimate => Device is null ? null : Estimates.FirstOrDefault(e => e.Device == Device);

    /// <summary>
    /// Expected time left: as the hub says, which goes by earlier runs that took as long as this one already
    /// does, else what is left of the forecast. Null without one, before the start, and once it is used up
    /// (then "left" would be a guess).
    /// </summary>
    public TimeSpan? Remaining(DateTimeOffset now)
    {
        if (Ends is { } ends && State.IsActive() && Started is not null) return ends > now ? ends - now : null;
        if (Forecast is not { } forecast || Elapsed(now) is not { } elapsed) return null;
        var left = forecast - elapsed;
        return left > TimeSpan.Zero ? left : null;
    }

    /// <summary>The job started and runs longer than anyone can tell.</summary>
    public bool PastForecast(DateTimeOffset now) =>
        Ends is { } ends && State.IsActive() && Started is not null ? ends <= now :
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
    /// <summary>A person can start the job there all the same.</summary>
    public bool CanForce { get; init; }
    /// <summary>What the run time is based on, e.g. "5 runs here".</summary>
    public string? Basis { get; init; }
    public Reason? BasisCode { get; init; }
    /// <summary>The expected run phase there, without waiting, waking and transfers.</summary>
    public TimeSpan? Run { get; init; }
    /// <summary>What the run takes there when nothing else goes on; null from older hubs.</summary>
    public TimeSpan? Usual { get; init; }
    /// <summary>What makes it take longer or shorter now.</summary>
    public IReadOnlyList<RunFactor> Factors { get; init; } = [];
    /// <summary>The cores the job would get when the device has fewer than it asks for; else 0.</summary>
    public double Cpus { get; init; }
    /// <summary>The same for its memory.</summary>
    public long Memory { get; init; }
    /// <summary>The device could take the job but has no free slot right now.</summary>
    public bool Busy { get; init; }
    /// <summary>How long the job would wait for a free slot; null when it would not wait.</summary>
    public TimeSpan? Wait { get; init; }
    /// <summary>How long the device needs to wake up; null when it is awake.</summary>
    public TimeSpan? Wake { get; init; }
    /// <summary>Total time until done there: waiting, waking, transfers and the run.</summary>
    public TimeSpan? Finish { get; init; }
}

/// <summary>One thing that makes a run take longer (or shorter, when negative) than usual.</summary>
public sealed record RunFactor(string Code, IReadOnlyDictionary<string, string> Args, TimeSpan Extra);

/// <summary>What the hub plans with for a job, next to what the job asks for; services included. 0 is unknown.</summary>
public sealed record JobNeeds(double Cpus, long Memory, double AsksCpus, long AsksMemory);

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
