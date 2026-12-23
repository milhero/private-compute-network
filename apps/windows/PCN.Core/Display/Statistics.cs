using PCN.Core.Models;

namespace PCN.Core.Display;

/// <summary>How far back the statistics page looks: today and the days before it, or everything.</summary>
public enum StatisticsSpan
{
    Today,
    ThreeDays,
    SevenDays,
    ThirtyDays,
    All,
}

/// <summary>What one bar of a chart stands for, which decides its label.</summary>
public enum BarUnit
{
    Hour,
    Weekday,
    Day,
    Week,
    Month,
}

/// <summary>How much a device or a project was used.</summary>
/// <param name="Color">The device's color; null for a project.</param>
/// <param name="Share">0 to 1 of the compute time of all.</param>
/// <param name="ActiveDays">Days on which a job of it finished.</param>
public sealed record Usage(string Name, string? Color, int Jobs, TimeSpan Compute, double Share, int ActiveDays);

/// <summary>Everything the statistics page shows for one span.</summary>
public sealed record StatisticsModel
{
    public required StatisticsSpan Span { get; init; }
    public required int Jobs { get; init; }
    public required TimeSpan Compute { get; init; }
    public required SuccessFigure Success { get; init; }
    /// <summary>Time saved against the server; null when nothing was.</summary>
    public SavedTime? Saved { get; init; }
    /// <summary>The days the span covers; for "all" those since the first job.</summary>
    public required int Days { get; init; }
    public required int ActiveDays { get; init; }
    /// <summary>The day of the first job, for "all".</summary>
    public DateTimeOffset? Since { get; init; }
    /// <summary>The day, or today the hour, with the most compute time.</summary>
    public ChartBar? Busiest { get; init; }
    /// <summary>Every device that runs jobs, the unused ones too; the busiest first.</summary>
    public required IReadOnlyList<Usage> Devices { get; init; }
    public required IReadOnlyList<Usage> Projects { get; init; }
    public required ComputeChart Chart { get; init; }
    public required BarUnit Unit { get; init; }
}

public static class Statistics
{
    /// <summary>The days one request for "all" covers, below the hub's limit of 366.</summary>
    public const int Window = 365;
    private const int MostWindows = 20;

    /// <summary>The days of a span, today included; null for "all".</summary>
    public static int? DaysOf(StatisticsSpan span) => span switch
    {
        StatisticsSpan.Today => 1,
        StatisticsSpan.ThreeDays => 3,
        StatisticsSpan.SevenDays => 7,
        StatisticsSpan.ThirtyDays => 30,
        _ => null,
    };

    /// <summary>From a local midnight to the end of today. "All" starts with its newest window.</summary>
    public static StatsQuery Query(StatisticsSpan span, DateTimeOffset now, TimeZoneInfo zone, StatsGroup group)
    {
        var today = TimeZoneInfo.ConvertTime(now, zone).DateTime.Date;
        return new StatsQuery(
            Zones.Instant(today.AddDays(1 - (DaysOf(span) ?? Window)), zone),
            Zones.Instant(today.AddDays(1), zone),
            span == StatisticsSpan.Today ? StatsBucket.Hour : StatsBucket.Day, Zones.Iana(zone), group);
    }

    /// <summary>
    /// Asks the hub for a span. It answers for a year at most, so "all" goes back year by year
    /// until one without a job.
    /// </summary>
    public static async Task<Stats> LoadAsync(Func<StatsQuery, Task<Stats>> ask, StatisticsSpan span, DateTimeOffset now, TimeZoneInfo zone, StatsGroup group)
    {
        var query = Query(span, now, zone, group);
        var parts = new List<Stats>();
        do
        {
            parts.Insert(0, await ask(query));
            var before = TimeZoneInfo.ConvertTime(query.From, zone).DateTime.AddDays(-Window);
            query = query with { From = Zones.Instant(before, zone), To = query.From };
        }
        while (span == StatisticsSpan.All && parts[0].Totals.Count > 0 && parts.Count < MostWindows);
        return Joined(parts);
    }

    public static StatisticsModel Build(StatisticsSpan span, Stats stats, Stats projects, IReadOnlyList<Device> devices, DateTimeOffset now, TimeZoneInfo zone)
    {
        var colors = Overview.Colors(devices);
        // "All" begins with the first job, not with the empty days of the window before it.
        var buckets = span == StatisticsSpan.All ? stats.Buckets.SkipWhile(b => b.Rows.Count == 0).ToList() : stats.Buckets;
        var bars = Overview.Bars(buckets, stats.To, stats.Bucket, colors, now);
        var (shown, unit) = Grouped(bars, span, zone);
        var succeeded = stats.Totals.Sum(r => r.Succeeded);
        var failed = stats.Totals.Sum(r => r.Failed);
        // A command line can own a job that never got a device; it is not a device to list.
        var runners = stats.Totals.Where(r => devices.FirstOrDefault(d => d.Name == r.Key)?.RunsJobs ?? true);
        var unused = devices.Where(d => d.RunsJobs && stats.Totals.All(r => r.Key != d.Name)).Select(d => new StatsRow { Key = d.Name });
        var busiest = bars.Count == 0 ? null : bars.MaxBy(b => b.Total);
        return new StatisticsModel
        {
            Span = span,
            Jobs = stats.Totals.Sum(r => r.Jobs),
            Compute = Sum(stats.Totals.Select(r => r.Compute)),
            Success = new SuccessFigure(succeeded, succeeded + failed, failed),
            Saved = stats.Saved is { Time.Ticks: > 0 } saved ? saved : null,
            Days = DaysOf(span) ?? buckets.Count,
            ActiveDays = span == StatisticsSpan.Today ? Math.Min(1, stats.Totals.Count) : buckets.Count(b => b.Rows.Count > 0),
            Since = span == StatisticsSpan.All && buckets.Count > 0 ? buckets[0].Start : null,
            Busiest = busiest is { Total.Ticks: > 0 } ? busiest : null,
            Devices = UsageOf(runners.Concat(unused).ToList(), stats.Buckets, colors),
            Projects = UsageOf(projects.Totals, projects.Buckets, []),
            Chart = new ComputeChart(stats.Bucket, shown, shown.Count == 0 ? TimeSpan.Zero : shown.Max(b => b.Total)),
            Unit = unit,
        };
    }

    private static List<Usage> UsageOf(IReadOnlyList<StatsRow> rows, IReadOnlyList<StatsSlice> buckets, Dictionary<string, string?> colors)
    {
        var active = buckets.SelectMany(b => b.Rows).Where(r => r.Jobs > 0).GroupBy(r => r.Key).ToDictionary(g => g.Key, g => g.Count());
        var all = Sum(rows.Select(r => r.Compute));
        return rows
            .Select(r => new Usage(r.Key, colors.GetValueOrDefault(r.Key), r.Jobs, r.Compute,
                all > TimeSpan.Zero ? r.Compute / all : 0, active.GetValueOrDefault(r.Key)))
            .OrderByDescending(u => u.Compute).ThenByDescending(u => u.Jobs).ThenBy(u => u.Name, StringComparer.Ordinal)
            .ToList();
    }

    /// <summary>A long history has too many days for one bar each: weeks up to half a year, then months.</summary>
    private static (IReadOnlyList<ChartBar> Bars, BarUnit Unit) Grouped(IReadOnlyList<ChartBar> bars, StatisticsSpan span, TimeZoneInfo zone)
    {
        switch (span)
        {
            case StatisticsSpan.Today: return (bars, BarUnit.Hour);
            case StatisticsSpan.ThreeDays or StatisticsSpan.SevenDays: return (bars, BarUnit.Weekday);
            case StatisticsSpan.ThirtyDays: return (bars, BarUnit.Day);
        }
        if (bars.Count <= 31) return (bars, BarUnit.Day);
        var weekly = bars.Count <= 183;
        DateTime StartOf(ChartBar bar)
        {
            var day = TimeZoneInfo.ConvertTime(bar.Start, zone).DateTime.Date;
            // Weeks start on Monday, as in the overview.
            return weekly ? day.AddDays(-(((int)day.DayOfWeek + 6) % 7)) : new DateTime(day.Year, day.Month, 1);
        }
        var groups = bars.GroupBy(StartOf).Select(g => new ChartBar(g.First().Start,
            // One order in every bar, whichever device was used first in it.
            g.SelectMany(b => b.Segments).GroupBy(s => s.Device).OrderBy(s => s.Key, StringComparer.Ordinal)
                .Select(s => new DeviceTime(s.Key, s.First().Color, Sum(s.Select(x => x.Time)))).ToList(),
            g.Any(b => b.IsCurrent))).ToList();
        return (groups, weekly ? BarUnit.Week : BarUnit.Month);
    }

    /// <summary>Consecutive answers as one. A median cannot be joined, so it is left out.</summary>
    public static Stats Joined(IReadOnlyList<Stats> parts)
    {
        if (parts.Count == 0) return Stats.Empty;
        if (parts.Count == 1) return parts[0];
        var saved = parts.Select(p => p.Saved).OfType<SavedTime>().ToList();
        return parts[^1] with
        {
            From = parts[0].From,
            Buckets = parts.SelectMany(p => p.Buckets).ToList(),
            Totals = parts.SelectMany(p => p.Totals).GroupBy(r => r.Key).OrderBy(g => g.Key, StringComparer.Ordinal).Select(g => new StatsRow
            {
                Key = g.Key,
                Jobs = g.Sum(r => r.Jobs),
                Succeeded = g.Sum(r => r.Succeeded),
                Failed = g.Sum(r => r.Failed),
                Cancelled = g.Sum(r => r.Cancelled),
                Compute = Sum(g.Select(r => r.Compute)),
            }).ToList(),
            Saved = saved.Count == 0 ? null : new SavedTime(saved[^1].BaselineTag, saved.Sum(s => s.Jobs), Sum(saved.Select(s => s.Time))),
        };
    }

    private static TimeSpan Sum(IEnumerable<TimeSpan> times) => times.Aggregate(TimeSpan.Zero, (sum, t) => sum + t);
}
