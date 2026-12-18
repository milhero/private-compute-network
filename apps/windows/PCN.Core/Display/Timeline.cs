using PCN.Core.Models;

namespace PCN.Core.Display;

/// <summary>A day's jobs as bars, one row per device, between two full hours.</summary>
public sealed record TimelineModel(DateTimeOffset Start, DateTimeOffset End, IReadOnlyList<DateTimeOffset> Ticks, DateTimeOffset? Now, IReadOnlyList<TimelineRow> Rows);

public sealed record TimelineRow(string Device, string? Color, IReadOnlyList<TimelineBar> Bars);

/// <summary>
/// A job's run. A running job ends now; <see cref="ExpectedEnd"/> is where its forecast says it
/// ends, drawn hatched from now on.
/// </summary>
public sealed record TimelineBar(Job Job, DateTimeOffset Start, DateTimeOffset End, DateTimeOffset? ExpectedEnd);

public static class Timeline
{
    /// <summary>The window spans at least this much, so a single short job does not fill it.</summary>
    public static readonly TimeSpan MinimumSpan = TimeSpan.FromHours(6);

    public static TimelineModel Build(IReadOnlyList<Job> jobs, IReadOnlyList<Device> devices,
        DateTimeOffset dayStart, DateTimeOffset dayEnd, DateTimeOffset now, TimeZoneInfo zone)
    {
        var bars = new List<(string Device, TimelineBar Bar)>();
        foreach (var job in jobs)
        {
            if (job.Started is not { } started || job.Device is not { } device) continue;
            var end = job.Finished ?? (job.State.IsActive() ? now : started);
            if (started >= dayEnd || end < dayStart) continue;
            DateTimeOffset? expected = job.State.IsActive() && job.Forecast is { } f && started + f > now ? started + f : null;
            bars.Add((device, new TimelineBar(job, Max(started, dayStart), Min(end, dayEnd), expected)));
        }

        var today = dayStart <= now && now < dayEnd;
        var latest = bars.Count == 0 ? (DateTimeOffset?)null : bars.Max(b => b.Bar.ExpectedEnd ?? b.Bar.End);
        var anchor = today ? Max(now, latest ?? now) : latest ?? dayEnd;
        var windowEnd = Min(Zones.CeilHour(anchor, zone), dayEnd);
        var earliest = bars.Count == 0 ? windowEnd : Zones.FloorHour(bars.Min(b => b.Bar.Start), zone);
        var windowStart = Max(Min(earliest, windowEnd - MinimumSpan), dayStart);
        if (windowEnd - windowStart < MinimumSpan) windowEnd = Min(windowStart + MinimumSpan, dayEnd);

        var colors = Overview.Colors(devices);
        var names = devices.Where(d => d.RunsJobs && (d.Online || d.LastSeen is not null)).Select(d => d.Name)
            .Concat(bars.Select(b => b.Device)).Distinct().ToList();
        var rows = names.Select(n => new TimelineRow(n, colors.GetValueOrDefault(n),
            bars.Where(b => b.Device == n).Select(b => b.Bar).OrderBy(b => b.Start).ToList())).ToList();

        return new TimelineModel(windowStart, windowEnd, Ticks(windowStart, windowEnd, zone),
            windowStart <= now && now <= windowEnd ? now : null, rows);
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
