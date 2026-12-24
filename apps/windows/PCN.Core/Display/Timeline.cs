using PCN.Core.Models;

namespace PCN.Core.Display;

/// <summary>A day's jobs as bars, one row per device, between two full hours.</summary>
public sealed record TimelineModel(DateTimeOffset Start, DateTimeOffset End, IReadOnlyList<DateTimeOffset> Ticks, DateTimeOffset? Now, IReadOnlyList<TimelineRow> Rows);

public sealed record TimelineRow(string Device, IReadOnlyList<TimelineBar> Bars);

/// <summary>
/// A job's run. A running job ends now; <see cref="ExpectedEnd"/> is where its forecast says it
/// ends, drawn fainter from now on.
/// </summary>
/// <param name="Lane">Its place from the top among the jobs beside it, from 0.</param>
/// <param name="Lanes">How many bars lie above each other there; 1 for a job that ran alone, so its bar has the full height.</param>
public sealed record TimelineBar(Job Job, DateTimeOffset Start, DateTimeOffset End, DateTimeOffset? ExpectedEnd, int Lane = 0, int Lanes = 1);

public static class Timeline
{
    /// <summary>The window spans at least this much, so a single short job does not fill it.</summary>
    public static readonly TimeSpan MinimumSpan = TimeSpan.FromHours(6);

    /// <summary>More bars than this above each other would be lines; further jobs share the last lane.</summary>
    public const int MostLanes = 3;

    /// <param name="devices">In the order of the rows.</param>
    public static TimelineModel Build(IReadOnlyList<Job> jobs, IReadOnlyList<Device> devices,
        DateTimeOffset dayStart, DateTimeOffset dayEnd, DateTimeOffset now, TimeZoneInfo zone)
    {
        var bars = new List<(string Device, TimelineBar Bar)>();
        foreach (var job in jobs)
        {
            if (job.Started is not { } started || job.Device is not { } device) continue;
            var end = job.Finished ?? (job.State.IsActive() ? now : started);
            if (started >= dayEnd || end < dayStart) continue;
            DateTimeOffset? expected = job.State.IsActive() && job.Remaining(now) is { } left ? now + left : null;
            bars.Add((device, new TimelineBar(job, Max(started, dayStart), Min(end, dayEnd), expected)));
        }

        var today = dayStart <= now && now < dayEnd;
        var latest = bars.Count == 0 ? (DateTimeOffset?)null : bars.Max(b => b.Bar.ExpectedEnd ?? b.Bar.End);
        var anchor = today ? Max(now, latest ?? now) : latest ?? dayEnd;
        var windowEnd = Min(Zones.CeilHour(anchor, zone), dayEnd);
        var earliest = bars.Count == 0 ? windowEnd : Zones.FloorHour(bars.Min(b => b.Bar.Start), zone);
        var windowStart = Max(Min(earliest, windowEnd - MinimumSpan), dayStart);
        if (windowEnd - windowStart < MinimumSpan) windowEnd = Min(windowStart + MinimumSpan, dayEnd);

        var names = devices.Where(d => d.RunsJobs && (d.Online || d.LastSeen is not null)).Select(d => d.Name)
            .Concat(bars.Select(b => b.Device)).Distinct().ToList();
        var rows = names.Select(n => Row(n, bars.Where(b => b.Device == n).Select(b => b.Bar))).ToList();

        return new TimelineModel(windowStart, windowEnd, Ticks(windowStart, windowEnd, zone),
            windowStart <= now && now <= windowEnd ? now : null, rows);
    }

    /// <summary>
    /// Puts each bar in the first lane that is free when it starts. Once all are free again, the
    /// next bar begins a new group with lanes of its own.
    /// </summary>
    private static TimelineRow Row(string device, IEnumerable<TimelineBar> bars)
    {
        var free = new List<DateTimeOffset>();
        var placed = new List<TimelineBar>();
        var group = 0;
        void Close()
        {
            for (var i = group; i < placed.Count; i++) placed[i] = placed[i] with { Lanes = Math.Max(1, free.Count) };
            group = placed.Count;
            free.Clear();
        }
        foreach (var bar in bars.OrderBy(b => b.Start).ThenBy(b => b.End))
        {
            if (free.All(end => end <= bar.Start)) Close();
            var lane = free.FindIndex(end => end <= bar.Start);
            if (lane < 0 && free.Count < MostLanes)
            {
                lane = free.Count;
                free.Add(default);
            }
            if (lane < 0) lane = MostLanes - 1;
            free[lane] = Max(free[lane], bar.ExpectedEnd ?? bar.End);
            placed.Add(bar with { Lane = lane });
        }
        Close();
        return new TimelineRow(device, placed);
    }

    private static List<DateTimeOffset> Ticks(DateTimeOffset start, DateTimeOffset end, TimeZoneInfo zone)
    {
        var hours = (end - start).TotalHours;
        var step = hours <= 8 ? 1 : hours <= 16 ? 2 : 3;
        var ticks = new List<DateTimeOffset>();
        // Hour by hour in real time: the night the clocks go back has two ticks at 2, the night
        // they go forward none at 2.
        for (var t = Zones.CeilHour(start, zone); t <= end; t = t.AddHours(1))
        {
            var local = TimeZoneInfo.ConvertTime(t, zone);
            if (local.Minute == 0 && local.Hour % step == 0) ticks.Add(t);
        }
        return ticks;
    }

    private static DateTimeOffset Max(DateTimeOffset a, DateTimeOffset b) => a > b ? a : b;
    private static DateTimeOffset Min(DateTimeOffset a, DateTimeOffset b) => a < b ? a : b;
}
