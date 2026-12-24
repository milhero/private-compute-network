import Foundation

/// A time offered under "keep computing until".
public struct ExtensionTime: Sendable, Hashable {
    public var until: Date
    /// It is on the next day and not in the night that belongs to today.
    public var tomorrow: Bool
}

/// The times a device can keep computing until: within a day, as the hub allows.
public enum ExtensionTimes {
    /// Late, very late, and through the night: hours of the day.
    private static let offered = [23, 1, 7]
    /// A time nearer than this is not worth an exception.
    private static let soonest: TimeInterval = 30 * 60
    private static let morning = 5

    /// The offered times that lie ahead, the nearest first.
    public static func suggested(now: Date, zone: TimeZone) -> [ExtensionTime] {
        offered.map { next(hour: $0, now: now, zone: zone) }
            .filter { $0.timeIntervalSince(now) >= soonest }
            .sorted()
            .map { ExtensionTime(until: $0, tomorrow: isTomorrow($0, now: now, zone: zone)) }
    }

    /// The next time the clocks show this time of day.
    public static func next(hour: Int, minute: Int = 0, now: Date, zone: TimeZone) -> Date {
        let clock = TimeInterval(hour * 3600 + minute * 60)
        let today = Zones.utc.startOfDay(for: Zones.wall(now, zone: zone))
        let at = Zones.instant(wall: today.addingTimeInterval(clock), zone: zone)
        return at > now ? at : Zones.instant(wall: today.adding(days: 1).addingTimeInterval(clock), zone: zone)
    }

    private static func isTomorrow(_ at: Date, now: Date, zone: TimeZone) -> Bool {
        at >= Zones.day(now, zone: zone).end && Zones.utc.component(.hour, from: Zones.wall(at, zone: zone)) >= morning
    }
}
