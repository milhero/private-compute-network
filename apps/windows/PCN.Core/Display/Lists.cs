using PCN.Core.Models;

namespace PCN.Core.Display;

/// <summary>Jobs on one device, or (with <see cref="Device"/> null) the jobs that wait for one.</summary>
public sealed record JobGroup(string? Device, string? Color, IReadOnlyList<Job> Jobs);

public static class JobsPage
{
    /// <summary>Running and assigned jobs per device in device order, then every waiting job, oldest first.</summary>
    public static IReadOnlyList<JobGroup> Build(IReadOnlyList<Job> jobs, IReadOnlyList<Device> devices)
    {
        var colors = Overview.Colors(devices);
        var order = devices.Select(d => d.Name).ToList();
        var groups = jobs.Where(j => j.State.IsActive() && j.Device is not null)
            .GroupBy(j => j.Device!)
            .OrderBy(g => order.IndexOf(g.Key) is var i and >= 0 ? i : int.MaxValue).ThenBy(g => g.Key, StringComparer.OrdinalIgnoreCase)
            .Select(g => new JobGroup(g.Key, colors.GetValueOrDefault(g.Key),
                g.OrderBy(j => j.Started ?? DateTimeOffset.MaxValue).ThenBy(j => j.Created).ToList()))
            .ToList();
        var waiting = jobs.Where(j => j.State == JobState.Queued).OrderBy(j => j.Created ?? DateTimeOffset.MaxValue).ToList();
        if (waiting.Count > 0) groups.Add(new JobGroup(null, null, waiting));
        return groups;
    }
}

public enum HistoryRange
{
    Today,
    ThreeDays,
    Week,
    Month,
    All,
}

/// <summary>The filters above the history table.</summary>
public sealed record HistoryFilter(string? Project, string? Device, JobState? State, HistoryRange Range)
{
    public static readonly HistoryFilter Default = new(null, null, null, HistoryRange.Week);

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
        return new JobQuery { Project = Project, Device = Device, State = State, Since = since, Before = before, Limit = pageSize };
    }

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
/// A project over the last 30 days: its latest runs, how often it succeeds, and how fast each device ran
/// <see cref="Compared"/>, the job most devices ran, then the most frequent.
/// </summary>
public sealed record ProjectSummary(string Project, IReadOnlyList<Job> LastRuns, int Succeeded, int Failed,
    string? Compared, IReadOnlyList<DeviceTime> MedianByDevice, string? Fastest, DateTimeOffset? LastActivity)
{
    /// <summary>Succeeded out of succeeded and failed; null when neither happened.</summary>
    public double? SuccessShare => Succeeded + Failed == 0 ? null : (double)Succeeded / (Succeeded + Failed);
}

public static class ProjectsPage
{
    public const int Days = 30;
    public const int LastRunsShown = 5;

    public static IReadOnlyList<ProjectSummary> Build(IReadOnlyList<Job> jobs, IReadOnlyList<Device> devices)
    {
        var colors = Overview.Colors(devices);
        return jobs.Where(j => j.Spec.Project.Length > 0).GroupBy(j => j.Spec.Project).Select(g =>
        {
            var finished = g.Where(j => j.State.IsTerminal()).OrderByDescending(j => j.Finished ?? j.Created).ToList();
            var compared = g.Where(j => j.State == JobState.Succeeded && j.Device is not null && (j.RunTime ?? j.Elapsed(j.Finished ?? default)) is not null)
                .GroupBy(j => j.Spec.Name)
                .OrderByDescending(n => n.Select(j => j.Device).Distinct().Count()).ThenByDescending(n => n.Count()).ThenBy(n => n.Key, StringComparer.Ordinal)
                .FirstOrDefault();
            var medians = (compared ?? Enumerable.Empty<Job>())
                .GroupBy(j => j.Device!)
                .Select(d => new DeviceTime(d.Key, colors.GetValueOrDefault(d.Key), Median(d.Select(j => (j.RunTime ?? j.Elapsed(j.Finished!.Value))!.Value))))
                .OrderBy(d => d.Time).ToList();
            return new ProjectSummary(g.Key, finished.Take(LastRunsShown).ToList(),
                g.Count(j => j.State == JobState.Succeeded), g.Count(j => j.State.IsFailure()),
                compared?.Key, medians, medians.Count >= 2 ? medians[0].Device : null,
                g.Max(j => j.Finished ?? j.Started ?? j.Created));
        })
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
