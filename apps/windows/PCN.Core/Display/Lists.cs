using PCN.Core.Models;

namespace PCN.Core.Display;

public enum HistoryRange
{
    Today,
    ThreeDays,
    Week,
    Month,
    All,
}

/// <summary>How a job ended, as the history filters it.</summary>
public enum Outcome
{
    Succeeded,
    Failed,
    Cancelled,
}

/// <summary>The filters above the history; a filter that is null lets everything through.</summary>
public sealed record HistoryFilter(string? Project, string? Device, Outcome? Outcome, HistoryRange Range)
{
    public static readonly HistoryFilter Default = new(null, null, null, HistoryRange.Week);

    /// <summary>The history holds what is over; what runs or waits is on the page "Now".</summary>
    private static IReadOnlyList<JobState> States(Outcome? outcome) => outcome switch
    {
        Display.Outcome.Succeeded => [JobState.Succeeded],
        Display.Outcome.Failed => [JobState.Failed, JobState.TimedOut, JobState.Lost],
        Display.Outcome.Cancelled => [JobState.Cancelled],
        _ => [JobState.Succeeded, JobState.Failed, JobState.TimedOut, JobState.Lost, JobState.Cancelled],
    };

    public JobQuery ToQuery(DateTimeOffset now, TimeZoneInfo zone, string? before, int pageSize)
    {
        var today = TimeZoneInfo.ConvertTime(now, zone).DateTime.Date;
        DateTimeOffset? since = Range switch
        {
            HistoryRange.Today => Zones.Instant(today, zone),
            HistoryRange.ThreeDays => Zones.Instant(today.AddDays(-2), zone),
            HistoryRange.Week => Zones.Instant(today.AddDays(-6), zone),
            HistoryRange.Month => Zones.Instant(today.AddDays(-29), zone),
            _ => null,
        };
        return new JobQuery { Project = Project, Device = Device, States = States(Outcome), Since = since, Before = before, Limit = pageSize };
    }

    /// <summary>The first day of a span of the statistics; null for "all".</summary>
    public static DateTimeOffset? Since(StatisticsSpan span, DateTimeOffset now, TimeZoneInfo zone) =>
        Statistics.DaysOf(span) is { } days ? Zones.Instant(TimeZoneInfo.ConvertTime(now, zone).DateTime.Date.AddDays(1 - days), zone) : null;

    /// <summary>The range that covers a span of the statistics.</summary>
    public static HistoryRange RangeOf(StatisticsSpan span) => span switch
    {
        StatisticsSpan.Today => HistoryRange.Today,
        StatisticsSpan.ThreeDays => HistoryRange.ThreeDays,
        StatisticsSpan.SevenDays => HistoryRange.Week,
        StatisticsSpan.ThirtyDays => HistoryRange.Month,
        _ => HistoryRange.All,
    };
}

/// <summary>A line of the history table; the duration is the run phase when the hub sent it.</summary>
public sealed record HistoryRow(Job Job, DateTimeOffset? Start, TimeSpan? Duration);

public static class HistoryPage
{
    public static IReadOnlyList<HistoryRow> Rows(IReadOnlyList<Job> jobs, DateTimeOffset now) =>
        jobs.Select(j => new HistoryRow(j, j.Started, j.RunTime ?? j.Elapsed(now))).ToList();

    /// <summary>The job the next page continues after; null when this page was the last.</summary>
    public static string? NextBefore(IReadOnlyList<Job> page, int pageSize) => page.Count >= pageSize && page.Count > 0 ? page[^1].Id : null;
}

/// <summary>The pages of a long list, numbered from 1.</summary>
public static class Pages
{
    public static int Count(int rows, int size) => Math.Max(1, (rows + size - 1) / size);

    /// <summary>
    /// The numbers to offer, null for a gap: the first and the last page and the ones around the
    /// open page. Always seven when there are more, so the row does not move under the pointer.
    /// </summary>
    public static IReadOnlyList<int?> Numbers(int page, int count)
    {
        if (count <= 7) return Enumerable.Range(1, count).Select(n => (int?)n).ToList();
        if (page <= 4) return [1, 2, 3, 4, 5, null, count];
        if (page >= count - 3) return [1, null, count - 4, count - 3, count - 2, count - 1, count];
        return [1, null, page - 1, page, page + 1, null, count];
    }
}

/// <summary>
/// A project in a span of days: its latest runs, how often it succeeds, and how long
/// <see cref="Compared"/> takes on each device, the job most devices ran, then the most frequent.
/// </summary>
/// <param name="Runs">The finished jobs.</param>
/// <param name="Compute">The time they computed.</param>
/// <param name="Typical">The median run time of <see cref="Compared"/> over all devices.</param>
/// <param name="Fastest">The device with the shortest median; null when only one ran the job.</param>
public sealed record ProjectSummary(string Project, int Runs, IReadOnlyList<Job> LastRuns, int Succeeded, int Failed, TimeSpan Compute,
    string? Compared, TimeSpan? Typical, IReadOnlyList<DeviceTime> MedianByDevice, string? Fastest, DateTimeOffset? LastActivity)
{
    /// <summary>Succeeded out of succeeded and failed; null when neither happened.</summary>
    public double? SuccessShare => Succeeded + Failed == 0 ? null : (double)Succeeded / (Succeeded + Failed);
}

public static class ProjectsPage
{
    public const int LastRunsShown = 5;

    public static IReadOnlyList<ProjectSummary> Build(IReadOnlyList<Job> jobs)
    {
        static TimeSpan? Ran(Job j) => j.RunTime ?? (j.Finished is { } end ? j.Elapsed(end) : null);
        return jobs.Where(j => j.Spec.Project.Length > 0).GroupBy(j => j.Spec.Project).Select(g =>
        {
            var finished = g.Where(j => j.State.IsTerminal()).OrderByDescending(j => j.Finished ?? j.Created).ToList();
            var compared = g.Where(j => j.State == JobState.Succeeded && j.Device is not null && Ran(j) is not null)
                .GroupBy(j => j.Spec.Name)
                .OrderByDescending(n => n.Select(j => j.Device).Distinct().Count()).ThenByDescending(n => n.Count()).ThenBy(n => n.Key, StringComparer.Ordinal)
                .FirstOrDefault();
            var medians = (compared ?? Enumerable.Empty<Job>())
                .GroupBy(j => j.Device!)
                .Select(d => new DeviceTime(d.Key, Median(d.Select(j => Ran(j)!.Value))))
                .OrderBy(d => d.Time).ToList();
            return new ProjectSummary(g.Key, finished.Count, finished.Take(LastRunsShown).ToList(),
                g.Count(j => j.State == JobState.Succeeded), g.Count(j => j.State.IsFailure()),
                finished.Aggregate(TimeSpan.Zero, (sum, j) => sum + (Ran(j) ?? TimeSpan.Zero)),
                compared?.Key, compared is null ? null : Median(compared.Select(j => Ran(j)!.Value)), medians, medians.Count >= 2 ? medians[0].Device : null,
                g.Max(j => j.Finished ?? j.Started ?? j.Created));
        })
        .Where(p => p.Runs > 0)
        .OrderByDescending(p => p.LastActivity)
        .ToList();
    }

    internal static TimeSpan Median(IEnumerable<TimeSpan> values)
    {
        var sorted = values.OrderBy(v => v).ToList();
        if (sorted.Count == 0) return TimeSpan.Zero;
        var mid = sorted.Count / 2;
        return sorted.Count % 2 == 1 ? sorted[mid] : (sorted[mid - 1] + sorted[mid]) / 2;
    }
}
