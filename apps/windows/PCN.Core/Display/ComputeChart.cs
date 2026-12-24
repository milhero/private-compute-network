using PCN.Core.Models;

namespace PCN.Core.Display;

/// <summary>Succeeded out of counted jobs (succeeded and failed; cancelled ones do not count).</summary>
public sealed record SuccessFigure(int Succeeded, int Counted, int Failed);

public sealed record DeviceTime(string Device, TimeSpan Time);

/// <summary>Compute time over time, one bar per hour, day, week or month.</summary>
public sealed record ComputeChart(IReadOnlyList<ChartBar> Bars, TimeSpan Max);

public sealed record ChartBar(DateTimeOffset Start, IReadOnlyList<DeviceTime> Devices, bool IsCurrent)
{
    public TimeSpan Total => Devices.Aggregate(TimeSpan.Zero, (sum, d) => sum + d.Time);

    /// <summary>One bar per bucket of the hub's answer, the empty ones too.</summary>
    internal static List<ChartBar> Of(IReadOnlyList<StatsSlice> buckets, DateTimeOffset? to, StatsBucket bucket, DateTimeOffset now)
    {
        var bars = new List<ChartBar>(buckets.Count);
        for (var i = 0; i < buckets.Count; i++)
        {
            var start = buckets[i].Start;
            var end = i + 1 < buckets.Count ? buckets[i + 1].Start
                : to ?? start + (bucket == StatsBucket.Hour ? TimeSpan.FromHours(1) : TimeSpan.FromDays(1));
            bars.Add(new ChartBar(start,
                buckets[i].Rows.Where(r => r.Compute > TimeSpan.Zero).Select(r => new DeviceTime(r.Key, r.Compute)).ToList(),
                start <= now && now < end));
        }
        return bars;
    }
}
