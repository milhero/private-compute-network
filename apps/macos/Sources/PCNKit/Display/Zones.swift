import Foundation

/// Time zone sums that hold on the nights the clocks change.
public enum Zones {
    /// Gregorian in UTC: calendar sums on wall-clock times, with no clock changes in the way.
    static let utc: Calendar = {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = TimeZone(identifier: "UTC")!
        return calendar
    }()

    /// The IANA name the hub needs.
    public static func iana(_ zone: TimeZone) -> String {
        ["GMT", "UTC", "Etc/UTC", "Etc/GMT"].contains(zone.identifier) ? "UTC" : zone.identifier
    }

    /// The wall-clock time of an instant in a zone, as if that time were in UTC.
    static func wall(_ instant: Date, zone: TimeZone) -> Date {
        instant.addingTimeInterval(TimeInterval(zone.secondsFromGMT(for: instant)))
    }

    /// The instant a wall-clock time stands for. A time skipped by a clock change moves to the
    /// first valid minute after it; a repeated time takes its first occurrence.
    static func instant(wall: Date, zone: TimeZone) -> Date {
        var wall = wall
        // A clock change skips at most a few hours; the loop ends long before its bound.
        for _ in 0..<(24 * 60) {
            let offsets = Set([-86400.0, 0, 86400].map { zone.secondsFromGMT(for: wall.addingTimeInterval($0)) })
            let valid = offsets.map { wall.addingTimeInterval(-TimeInterval($0)) }
                .filter { Zones.wall($0, zone: zone) == wall }
            if let first = valid.min() { return first }
            wall = wall.addingTimeInterval(60)
        }
        return wall
    }

    /// The instant of a local date and time, by `instant(wall:zone:)`'s rules.
    public static func instant(year: Int, month: Int, day: Int, hour: Int = 0, minute: Int = 0, zone: TimeZone) -> Date {
        let wall = utc.date(from: DateComponents(year: year, month: month, day: day, hour: hour, minute: minute))!
        return instant(wall: wall, zone: zone)
    }

    /// The day an instant falls on: from local midnight to the next one, which is 23 or 25 hours
    /// later when the clocks change.
    public static func day(_ now: Date, zone: TimeZone) -> (start: Date, end: Date) {
        let today = utc.startOfDay(for: wall(now, zone: zone))
        return (instant(wall: today, zone: zone), instant(wall: today.adding(days: 1), zone: zone))
    }

    /// The local full hour at or before an instant. Worked out on the instant itself, so in the
    /// hour that repeats when the clocks go back, each of the two hours is its own.
    public static func floorHour(_ t: Date, zone: TimeZone) -> Date {
        var intoHour = wall(t, zone: zone).timeIntervalSinceReferenceDate.truncatingRemainder(dividingBy: 3600)
        if intoHour < 0 { intoHour += 3600 }
        return t.addingTimeInterval(-intoHour)
    }

    /// The local full hour at or after an instant; never before it.
    public static func ceilHour(_ t: Date, zone: TimeZone) -> Date {
        let floor = floorHour(t, zone: zone)
        return floor == t ? t : floor.addingTimeInterval(3600)
    }
}

extension Date {
    /// Whole days or months later on a wall-clock time, with no clock changes in the way.
    func adding(days: Int = 0, months: Int = 0) -> Date {
        Zones.utc.date(byAdding: DateComponents(month: months, day: days), to: self)!
    }
}
