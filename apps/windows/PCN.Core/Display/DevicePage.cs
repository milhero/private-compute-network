using PCN.Core.Models;

namespace PCN.Core.Display;

/// <summary>How far back a device's curves go.</summary>
public enum DeviceSpan
{
    Hour,
    Day,
    Week,
}

/// <summary>One curve: a value by name with its mean in each step; null where nothing was measured.</summary>
public sealed record Curve(string Sensor, IReadOnlyList<double?> Points);

/// <summary>
/// The curves of a device in steps of the same length. Everything in <paramref name="Load"/> is in
/// percent of what the device has, <paramref name="Heat"/> is in degrees.
/// </summary>
public sealed record DeviceCurves(
    DeviceSpan Span, DateTimeOffset Start, TimeSpan Step, int Count,
    IReadOnlyList<Curve> Load, IReadOnlyList<Curve> Heat, IReadOnlyList<DateTimeOffset> Ticks)
{
    /// <summary>Where a time lies between the start (0) and the end (1).</summary>
    public double Position(DateTimeOffset at) => (at - Start) / (Step * Count);
}

/// <summary>What the page of one device works out from the hub's measurements.</summary>
public static class DevicePage
{
    /// <summary>The used share of the memory, worked out from what is free.</summary>
    public const string Memory = "memory";

    /// <summary>What the curves need from the hub.</summary>
    public static readonly IReadOnlyList<string> Values = ["cpu_percent", "gpu_percent", "mem_free", "host_mem_free", "cpu_temp", "gpu_temp"];

    public static int Hours(DeviceSpan span) => span switch { DeviceSpan.Hour => 1, DeviceSpan.Day => 24, _ => 24 * 7 };

    private static (TimeSpan Step, int Count) Grid(DeviceSpan span) => span switch
    {
        DeviceSpan.Hour => (TimeSpan.FromMinutes(1), 60),
        DeviceSpan.Day => (TimeSpan.FromMinutes(10), 144),
        _ => (TimeSpan.FromHours(1), 168),
    };

    public static DeviceCurves Curves(DeviceMeasurements measured, Device device, DeviceSpan span, DateTimeOffset now, TimeZoneInfo zone)
    {
        var (step, count) = Grid(span);
        // The current step is the last one.
        var end = new DateTimeOffset(now.UtcTicks / step.Ticks * step.Ticks + step.Ticks, TimeSpan.Zero);
        var start = end - step * count;
        Curve? Line(string name, string sensor, Func<double, double>? change = null)
        {
            var sums = new double[count];
            var samples = new int[count];
            foreach (var point in measured.Points)
            {
                var i = (int)Math.Floor((point.At - start) / step);
                if (i < 0 || i >= count || !point.Values.TryGetValue(sensor, out var value)) continue;
                sums[i] += value.Mean * value.Samples;
                samples[i] += value.Samples;
            }
            if (samples.All(n => n == 0)) return null;
            double? Mean(int i) => samples[i] == 0 ? null : change is null ? sums[i] / samples[i] : change(sums[i] / samples[i]);
            return new Curve(name, Enumerable.Range(0, count).Select(Mean).ToList());
        }
        var total = device.Load.Memory.Total;
        var memory = total <= 0 ? null : Line(Memory, device.Load.HostMemTotal > 0 ? "host_mem_free" : "mem_free",
            free => Math.Clamp(100 * (1 - free / total), 0, 100));
        return new DeviceCurves(span, start, step, count,
            new[] { Line("cpu_percent", "cpu_percent"), Line("gpu_percent", "gpu_percent"), memory }.OfType<Curve>().ToList(),
            new[] { Line("cpu_temp", "cpu_temp"), Line("gpu_temp", "gpu_temp") }.OfType<Curve>().ToList(),
            Ticks(span, start, end, zone).ToList());
    }

    /// <summary>Every ten minutes, every third hour, or noon in the middle of each day, as clocks on the wall show it.</summary>
    private static IEnumerable<DateTimeOffset> Ticks(DeviceSpan span, DateTimeOffset start, DateTimeOffset end, TimeZoneInfo zone)
    {
        // Ten minutes divide the offset of every zone in use, but not a start in the middle of them.
        var step = span == DeviceSpan.Hour ? TimeSpan.FromMinutes(1) : TimeSpan.FromMinutes(10);
        for (var t = start; t <= end; t += step)
        {
            var wall = TimeZoneInfo.ConvertTime(t, zone);
            var shown = span switch
            {
                DeviceSpan.Hour => wall.Minute % 10 == 0,
                DeviceSpan.Day => wall.Minute == 0 && wall.Hour % 3 == 0,
                _ => wall.Minute == 0 && wall.Hour == 12,
            };
            if (shown) yield return t;
        }
    }
}
