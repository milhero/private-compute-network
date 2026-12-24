namespace PCN.Core.Display;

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

    /// <summary>The local day an instant lies in, from midnight to midnight.</summary>
    public static (DateTimeOffset Start, DateTimeOffset End) Day(DateTimeOffset t, TimeZoneInfo zone)
    {
        var day = TimeZoneInfo.ConvertTime(t, zone).DateTime.Date;
        return (Instant(day, zone), Instant(day.AddDays(1), zone));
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
