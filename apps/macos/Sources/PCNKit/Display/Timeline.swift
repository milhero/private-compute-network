import Foundation

/// A day's jobs as bars, one row per device, between two full hours.
public struct TimelineModel: Sendable, Hashable {
    public var start: Date
    public var end: Date
    public var ticks: [Date]
    /// Where the "now" line goes; nil when now is outside the window.
    public var now: Date?
    public var rows: [TimelineRow]
}

public struct TimelineRow: Sendable, Hashable, Identifiable {
    public var device: String
    public var color: String?
    public var bars: [TimelineBar]

    public var id: String { device }
}

/// A job's run. A running job ends now; `expectedEnd` is where its forecast says it ends, drawn
/// hatched from now on.
public struct TimelineBar: Sendable, Hashable, Identifiable {
    public var job: Job
    public var start: Date
    public var end: Date
    public var expectedEnd: Date?

    public var id: String { job.id }
}

public enum Timeline {
    /// The window spans at least this much, so a single short job does not fill it.
    public static let minimumSpan: TimeInterval = 6 * 3600

    public static func build(jobs: [Job], devices: [Device], dayStart: Date, dayEnd: Date, now: Date, zone: TimeZone) -> TimelineModel {
        var bars: [(device: String, bar: TimelineBar)] = []
        for job in jobs {
            guard let started = job.started, let device = job.device else { continue }
            let end = job.finished ?? (job.state.isActive ? now : started)
            if started >= dayEnd || end < dayStart { continue }
            var expected: Date?
            if job.state.isActive, let forecast = job.forecast, started.addingTimeInterval(forecast) > now {
                expected = started.addingTimeInterval(forecast)
            }
            bars.append((device, TimelineBar(job: job, start: max(started, dayStart), end: min(end, dayEnd), expectedEnd: expected)))
        }

        let today = dayStart <= now && now < dayEnd
        let latest = bars.map { $0.bar.expectedEnd ?? $0.bar.end }.max()
        let anchor = today ? max(now, latest ?? now) : latest ?? dayEnd
        var windowEnd = min(Zones.ceilHour(anchor, zone: zone), dayEnd)
        let earliest = bars.map(\.bar.start).min().map { Zones.floorHour($0, zone: zone) } ?? windowEnd
        let windowStart = max(min(earliest, windowEnd.addingTimeInterval(-minimumSpan)), dayStart)
        if windowEnd.timeIntervalSince(windowStart) < minimumSpan {
            windowEnd = min(windowStart.addingTimeInterval(minimumSpan), dayEnd)
        }

        let colors = Overview.colorsByName(devices)
        var names: [String] = []
        for name in devices.filter({ $0.runsJobs && ($0.online || $0.lastSeen != nil) }).map(\.name) + bars.map(\.device)
        where !names.contains(name) {
            names.append(name)
        }
        let rows = names.map { name in
            TimelineRow(device: name, color: colors[name] ?? nil,
                        bars: bars.filter { $0.device == name }.map(\.bar).sorted { $0.start < $1.start })
        }
        return TimelineModel(start: windowStart, end: windowEnd, ticks: ticks(windowStart, windowEnd, zone: zone),
                             now: windowStart <= now && now <= windowEnd ? now : nil, rows: rows)
    }

    private static func ticks(_ start: Date, _ end: Date, zone: TimeZone) -> [Date] {
        let hours = end.timeIntervalSince(start) / 3600
        let step = hours <= 8 ? 1 : hours <= 16 ? 2 : 3
        var ticks: [Date] = []
        // Hour by hour in real time: the night the clocks go back has two ticks at 2, the night
        // they go forward none at 2.
        var t = Zones.ceilHour(start, zone: zone)
        while t <= end {
            let local = Zones.utc.dateComponents([.hour, .minute], from: Zones.wall(t, zone: zone))
            if local.minute == 0, (local.hour ?? 0) % step == 0 { ticks.append(t) }
            t = t.addingTimeInterval(3600)
        }
        return ticks
    }
}
