using PCN.Core.Models;

namespace PCN.Core.Display;

/// <summary>
/// The ranges and positions of the device limit sliders, in whole cores and gigabytes, matching
/// the bounds the agent checks: 1 core up to all of them, 1 GB up to the memory the agent sees
/// minus 2 GB, and a cache of at least 2 GB.
/// </summary>
public static class DeviceSliders
{
    public const long GiB = 1L << 30;
    private const int MemoryHeadroomGiB = 2;
    private const int MinimumCacheGiB = 2;

    public static (int Min, int Max) Cpus(LocalSettings s) => (1, Math.Max(1, s.Hardware.Cpus));

    /// <summary>A limit of 0 means none: all cores.</summary>
    public static int CpuValue(LocalSettings s)
    {
        var (min, max) = Cpus(s);
        return s.Limits.Cpus <= 0 ? max : Math.Clamp((int)Math.Round(s.Limits.Cpus, MidpointRounding.AwayFromZero), min, max);
    }

    public static (int Min, int Max) MemoryGiB(LocalSettings s) =>
        (1, (int)Math.Max(1, s.Hardware.Memory / GiB - MemoryHeadroomGiB));

    /// <summary>A limit of 0 means none: as much as the agent allows.</summary>
    public static int MemoryValue(LocalSettings s)
    {
        var (min, max) = MemoryGiB(s);
        return s.Limits.Memory <= 0 ? max : Math.Clamp((int)Math.Round((double)s.Limits.Memory / GiB), min, max);
    }

    /// <summary>Up to what the cache and the free disk space hold together, and never below the current limit.</summary>
    public static (int Min, int Max) CacheGiB(LocalSettings s)
    {
        var room = (s.Hardware.DiskFree + s.Hardware.CacheUsed) / GiB;
        var current = (long)Math.Ceiling((double)s.CacheLimit / GiB);
        return (MinimumCacheGiB, (int)Math.Max(MinimumCacheGiB, Math.Max(room, current)));
    }

    public static int CacheValue(LocalSettings s)
    {
        var (min, max) = CacheGiB(s);
        return Math.Clamp((int)Math.Round((double)s.CacheLimit / GiB), min, max);
    }

    public static long Bytes(int gigabytes) => gigabytes * GiB;
}
