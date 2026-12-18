namespace PCN.Core.Models;

public enum StatsBucket
{
    Day,
    Hour,
}

public enum StatsGroup
{
    Device,
    Project,
}

/// <summary>What <c>GET /v1/stats</c> is asked for; times are sent in UTC, buckets follow <see cref="TimeZone"/>.</summary>
public sealed record StatsQuery(DateTimeOffset From, DateTimeOffset To, StatsBucket Bucket, string TimeZone, StatsGroup Group);

/// <summary>Finished jobs per hour or day and per device or project. Mirrors <c>api.Stats</c>.</summary>
public sealed record Stats
{
    public static readonly Stats Empty = new();

    public DateTimeOffset? From { get; init; }
    public DateTimeOffset? To { get; init; }
    public StatsBucket Bucket { get; init; }
    public StatsGroup Group { get; init; }
    /// <summary>Every bucket of the range in order, empty ones included.</summary>
    public IReadOnlyList<StatsSlice> Buckets { get; init; } = [];
    public IReadOnlyList<StatsRow> Totals { get; init; } = [];
    /// <summary>Time saved against the baseline devices; null when no device has the baseline tag.</summary>
    public SavedTime? Saved { get; init; }
}

/// <summary>One hour or day, starting at <see cref="Start"/>, with a row per device or project.</summary>
public sealed record StatsSlice(DateTimeOffset Start, IReadOnlyList<StatsRow> Rows);

public sealed record StatsRow
{
    public required string Key { get; init; }
    public int Jobs { get; init; }
    public int Succeeded { get; init; }
    /// <summary>Failed, timed out and lost jobs.</summary>
    public int Failed { get; init; }
    public int Cancelled { get; init; }
    /// <summary>The run phases of all counted jobs together.</summary>
    public TimeSpan Compute { get; init; }
    public TimeSpan MedianRun { get; init; }
}

/// <summary>How much shorter succeeded jobs ran than expected on the baseline; negative when slower.</summary>
public sealed record SavedTime(string BaselineTag, int Jobs, TimeSpan Time);
