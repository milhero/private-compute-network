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
    public var bars: [TimelineBar]

    public var id: String { device }
}

/// A job's run. A running job ends now; `expectedEnd` is where its forecast says it ends, drawn
/// fainter from now on.
public struct TimelineBar: Sendable, Hashable, Identifiable {
    public var job: Job
    public var start: Date
    public var end: Date
    public var expectedEnd: Date?
    /// Its place from the top among the jobs beside it, from 0.
    public var lane = 0
    /// How many bars lie above each other there; 1 for a job that ran alone, so its bar has the full height.
    public var lanes = 1

    public var id: String { job.id }
}

public enum Timeline {
    /// The window spans at least this much, so a single short job does not fill it.
    public static let minimumSpan: TimeInterval = 6 * 3600
    /// More bars than this above each other would be lines; further jobs share the last lane.
    public static let mostLanes = 3

    /// The rows are in the order of `devices`.
    public static func build(jobs: [Job], devices: [Device], dayStart: Date, dayEnd: Date, now: Date, zone: TimeZone) -> TimelineModel {
        var bars: [(device: String, bar: TimelineBar)] = []
        for job in jobs {
            guard let started = job.started, let device = job.device else { continue }
            let end = job.finished ?? (job.state.isActive ? now : started)
            if started >= dayEnd || end < dayStart { continue }
            let expected = job.state.isActive ? job.remaining(at: now).map(now.addingTimeInterval) : nil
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

        var names: [String] = []
        for name in devices.filter({ $0.runsJobs && ($0.online || $0.lastSeen != nil) }).map(\.name) + bars.map(\.device)
        where !names.contains(name) {
            names.append(name)
        }
        let rows = names.map { name in
            TimelineRow(device: name, bars: laned(bars.filter { $0.device == name }.map(\.bar)))
        }
        return TimelineModel(start: windowStart, end: windowEnd, ticks: ticks(windowStart, windowEnd, zone: zone),
                             now: windowStart <= now && now <= windowEnd ? now : nil, rows: rows)
    }

    /// Puts each bar in the first lane that is free when it starts. Once all are free again, the next
    /// bar begins a new group with lanes of its own.
    private static func laned(_ bars: [TimelineBar]) -> [TimelineBar] {
        var free: [Date] = []
        var placed: [TimelineBar] = []
        var group = 0
        func close() {
            for index in group..<placed.count { placed[index].lanes = max(1, free.count) }
            group = placed.count
            free = []
        }
        for var bar in bars.sorted(by: { ($0.start, $0.end) < ($1.start, $1.end) }) {
            if free.allSatisfy({ $0 <= bar.start }) { close() }
            var lane = free.firstIndex { $0 <= bar.start } ?? mostLanes - 1
            if !free.contains(where: { $0 <= bar.start }) && free.count < mostLanes {
                lane = free.count
                free.append(.distantPast)
            }
            free[lane] = max(free[lane], bar.expectedEnd ?? bar.end)
            bar.lane = lane
            placed.append(bar)
        }
        close()
        return placed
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
