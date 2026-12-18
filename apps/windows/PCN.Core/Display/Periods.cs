using PCN.Core.Models;

namespace PCN.Core.Display;

/// <summary>The time span the overview's figures and chart cover.</summary>
public enum Period
{
    Today,
    Week,
    Month,
}

/// <summary>
/// A period in the user's time zone, the matching bucket for the chart, and the stretch of the
/// period before to compare with: from its start up to the same point in time, so the morning is
/// not measured against a whole day.
/// </summary>
public sealed record PeriodRange(DateTimeOffset From, DateTimeOffset To, DateTimeOffset PreviousFrom, DateTimeOffset PreviousTo, StatsBucket Bucket)
{
    public static PeriodRange For(Period period, DateTimeOffset now, TimeZoneInfo zone)
    {
        var local = TimeZoneInfo.ConvertTime(now, zone).DateTime.Date;
        var (start, end, previous) = period switch
        {
            Period.Today => (local, local.AddDays(1), local.AddDays(-1)),
            Period.Week => Week(local),
            _ => (new DateTime(local.Year, local.Month, 1), new DateTime(local.Year, local.Month, 1).AddMonths(1),
                new DateTime(local.Year, local.Month, 1).AddMonths(-1)),
        };
        var from = Zones.Instant(start, zone);
        var previousFrom = Zones.Instant(previous, zone);
        // Up to the same time by the clock: the day after the clocks went back, noon is compared
        // with noon, not with 12 hours into a day that had 25.
        var elapsed = TimeZoneInfo.ConvertTime(now, zone).DateTime - start;
        var previousTo = Zones.Instant(previous + elapsed, zone);
        if (previousTo > from) previousTo = from;
        return new PeriodRange(from, Zones.Instant(end, zone), previousFrom, previousTo,
            period == Period.Today ? StatsBucket.Hour : StatsBucket.Day);
    }

    private static (DateTime, DateTime, DateTime) Week(DateTime day)
    {
        // Weeks start on Monday, as in ISO 8601 and in Germany.
        var monday = day.AddDays(-(((int)day.DayOfWeek + 6) % 7));
        return (monday, monday.AddDays(7), monday.AddDays(-7));
    }

    public StatsQuery Current(TimeZoneInfo zone, StatsGroup group = StatsGroup.Device) => new(From, To, Bucket, Zones.Iana(zone), group);

    public StatsQuery Previous(TimeZoneInfo zone) => new(PreviousFrom, PreviousTo, Bucket, Zones.Iana(zone), StatsGroup.Device);
}

public static class Zones
{
    /// <summary>The IANA name the hub needs; Windows names its zones differently.</summary>
    public static string Iana(TimeZoneInfo zone)
    {
        if (zone == TimeZoneInfo.Utc || zone.Id is "UTC" or "Etc/UTC") return "UTC";
        if (zone.HasIanaId) return zone.Id;
        return TimeZoneInfo.TryConvertWindowsIdToIanaId(zone.Id, out var iana) ? iana : "UTC";
    }

    /// <summary>
    /// The instant a local wall-clock time stands for. A time skipped by a clock change moves to
    /// the first valid minute after it; a repeated time takes its first occurrence.
    /// </summary>
    public static DateTimeOffset Instant(DateTime local, TimeZoneInfo zone)
    {
        local = DateTime.SpecifyKind(local, DateTimeKind.Unspecified);
        while (zone.IsInvalidTime(local)) local = local.AddMinutes(1);
        var offset = zone.IsAmbiguousTime(local) ? zone.GetAmbiguousTimeOffsets(local).Max() : zone.GetUtcOffset(local);
        return new DateTimeOffset(local, offset);
    }

    /// <summary>
    /// The local full hour at or before an instant. Worked out on the instant itself, so in the
    /// hour that repeats when the clocks go back, each of the two hours is its own.
    /// </summary>
    public static DateTimeOffset FloorHour(DateTimeOffset t, TimeZoneInfo zone)
    {
        var local = TimeZoneInfo.ConvertTime(t, zone);
        return local - (local.TimeOfDay - TimeSpan.FromHours(local.Hour));
    }

    /// <summary>The local full hour at or after an instant; never before it.</summary>
    public static DateTimeOffset CeilHour(DateTimeOffset t, TimeZoneInfo zone)
    {
        var floor = FloorHour(t, zone);
        return floor == t ? t : floor.AddHours(1);
    }
}
