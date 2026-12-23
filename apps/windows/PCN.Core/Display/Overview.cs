using PCN.Core.Models;

namespace PCN.Core.Display;

/// <summary>Everything the overview page shows, for one period.</summary>
public sealed record OverviewModel
{
    public required JobsFigure Jobs { get; init; }
    public required ComputeFigure Compute { get; init; }
    public required SuccessFigure Success { get; init; }
    /// <summary>Time saved against the server; null hides the figure (no device has the baseline tag).</summary>
    public SavedTime? Saved { get; init; }
    /// <summary>Jobs running now, the longest running first.</summary>
    public IReadOnlyList<RunningJob> Running { get; init; } = [];
    /// <summary>The next two waiting jobs, oldest first.</summary>
    public IReadOnlyList<Job> Next { get; init; } = [];
    /// <summary>How many jobs wait in all.</summary>
    public int Waiting { get; init; }
    public required ComputeChart Chart { get; init; }
    /// <summary>The last four finished jobs, newest first.</summary>
    public IReadOnlyList<Job> Recent { get; init; } = [];
}

/// <summary>Finished jobs in the period and the difference to the same stretch of the period before.</summary>
public sealed record JobsFigure(int Count, int Delta);

public sealed record ComputeFigure(TimeSpan Total, IReadOnlyList<DeviceTime> PerDevice);

/// <summary>Succeeded out of counted jobs (succeeded and failed; cancelled ones do not count).</summary>
public sealed record SuccessFigure(int Succeeded, int Counted, int Failed);

/// <summary>A time for one device, with the device's color name (null before the hub gave it one).</summary>
public sealed record DeviceTime(string Device, string? Color, TimeSpan Time);

public sealed record RunningJob(Job Job, string? Color, double? Progress, TimeSpan? Remaining, bool Overrun);

public sealed record ComputeChart(StatsBucket Bucket, IReadOnlyList<ChartBar> Bars, TimeSpan Max);

public sealed record ChartBar(DateTimeOffset Start, IReadOnlyList<DeviceTime> Segments, bool IsCurrent)
{
    public TimeSpan Total => Segments.Aggregate(TimeSpan.Zero, (sum, s) => sum + s.Time);
}

public static class Overview
{
    public static OverviewModel Build(Stats current, Stats previous, IReadOnlyList<Job> jobs, IReadOnlyList<Device> devices, DateTimeOffset now)
    {
        var colors = Colors(devices);
        var totals = current.Totals;
        var succeeded = totals.Sum(r => r.Succeeded);
        var failed = totals.Sum(r => r.Failed);
        var queued = jobs.Where(j => j.State == JobState.Queued).OrderBy(j => j.Created ?? DateTimeOffset.MaxValue).ToList();
        return new OverviewModel
        {
            Jobs = new JobsFigure(totals.Sum(r => r.Jobs), totals.Sum(r => r.Jobs) - previous.Totals.Sum(r => r.Jobs)),
            Compute = new ComputeFigure(
                totals.Aggregate(TimeSpan.Zero, (sum, r) => sum + r.Compute),
                totals.Where(r => r.Compute > TimeSpan.Zero).OrderByDescending(r => r.Compute)
                    .Select(r => new DeviceTime(r.Key, colors.GetValueOrDefault(r.Key), r.Compute)).ToList()),
            Success = new SuccessFigure(succeeded, succeeded + failed, failed),
            Saved = current.Saved is { Time.Ticks: > 0 } saved ? saved : null,
            Running = jobs.Where(j => j.State.IsActive())
                .OrderBy(j => j.Started ?? DateTimeOffset.MaxValue)
                .Select(j => Running(j, colors.GetValueOrDefault(j.Device ?? ""), now)).ToList(),
            Next = queued.Take(2).ToList(),
            Waiting = queued.Count,
            Chart = Chart(current, colors, now),
            Recent = jobs.Where(j => j.State.IsTerminal() && j.Finished is not null)
                .OrderByDescending(j => j.Finished).Take(4).ToList(),
        };
    }

    internal static Dictionary<string, string?> Colors(IReadOnlyList<Device> devices) =>
        devices.GroupBy(d => d.Name).ToDictionary(g => g.Key, g => g.First().Color);

    private static RunningJob Running(Job job, string? color, DateTimeOffset now)
    {
        if (job.Forecast is not { } forecast || forecast <= TimeSpan.Zero || job.Elapsed(now) is not { } elapsed)
            return new RunningJob(job, color, null, null, false);
        var overrun = elapsed >= forecast;
        return new RunningJob(job, color, Math.Min(1, elapsed / forecast), overrun ? null : forecast - elapsed, overrun);
    }

    private static ComputeChart Chart(Stats stats, Dictionary<string, string?> colors, DateTimeOffset now)
    {
        var bars = Bars(stats.Buckets, stats.To, stats.Bucket, colors, now);
        return new ComputeChart(stats.Bucket, bars, bars.Count == 0 ? TimeSpan.Zero : bars.Max(b => b.Total));
    }

    internal static List<ChartBar> Bars(IReadOnlyList<StatsSlice> buckets, DateTimeOffset? to, StatsBucket bucket, Dictionary<string, string?> colors, DateTimeOffset now)
    {
        var bars = new List<ChartBar>(buckets.Count);
        for (var i = 0; i < buckets.Count; i++)
        {
            var start = buckets[i].Start;
            var end = i + 1 < buckets.Count ? buckets[i + 1].Start
                : to ?? start + (bucket == StatsBucket.Hour ? TimeSpan.FromHours(1) : TimeSpan.FromDays(1));
            bars.Add(new ChartBar(start,
                buckets[i].Rows.Where(r => r.Compute > TimeSpan.Zero)
                    .Select(r => new DeviceTime(r.Key, colors.GetValueOrDefault(r.Key), r.Compute)).ToList(),
                start <= now && now < end));
        }
        return bars;
    }
}
