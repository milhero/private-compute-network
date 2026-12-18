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
    /// <summary>The run time the hub expected when it assigned the job; null when it sent none.</summary>
    public TimeSpan? Forecast { get; init; }
    public DateTimeOffset? Created { get; init; }
    public DateTimeOffset? Started { get; init; }
    public DateTimeOffset? Finished { get; init; }

    /// <summary>Time since the job started, or null before it started.</summary>
    public TimeSpan? Elapsed(DateTimeOffset now)
    {
        if (Started is not { } started) return null;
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
