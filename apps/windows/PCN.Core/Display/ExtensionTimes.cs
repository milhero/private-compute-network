namespace PCN.Core.Display;

/// <summary>A time offered under "keep computing until".</summary>
/// <param name="Tomorrow">It is on the next day and not in the night that belongs to today.</param>
public sealed record ExtensionTime(DateTimeOffset Until, bool Tomorrow);

/// <summary>The times a device can keep computing until: within a day, as the hub allows.</summary>
public static class ExtensionTimes
{
    /// <summary>Late, very late, and through the night.</summary>
    private static readonly TimeSpan[] Offered = [TimeSpan.FromHours(23), TimeSpan.FromHours(1), TimeSpan.FromHours(7)];

    /// <summary>A time nearer than this is not worth an exception.</summary>
    private static readonly TimeSpan Soonest = TimeSpan.FromMinutes(30);

    private static readonly TimeSpan Morning = TimeSpan.FromHours(5);

    /// <summary>The offered times that lie ahead, the nearest first.</summary>
    public static IReadOnlyList<ExtensionTime> Suggested(DateTimeOffset now, TimeZoneInfo zone) =>
        Offered.Select(clock => Next(clock, now, zone)).Where(t => t - now >= Soonest).Order()
            .Select(t => new ExtensionTime(t, IsTomorrow(t, now, zone))).ToList();

    /// <summary>The next time the clocks show this time of day.</summary>
    public static DateTimeOffset Next(TimeSpan clock, DateTimeOffset now, TimeZoneInfo zone)
    {
        var today = TimeZoneInfo.ConvertTime(now, zone).Date;
        var at = Zones.Instant(today + clock, zone);
        return at > now ? at : Zones.Instant(today.AddDays(1) + clock, zone);
    }

    private static bool IsTomorrow(DateTimeOffset at, DateTimeOffset now, TimeZoneInfo zone)
    {
        var local = TimeZoneInfo.ConvertTime(at, zone);
        return local.Date > TimeZoneInfo.ConvertTime(now, zone).Date && local.TimeOfDay >= Morning;
    }
}
