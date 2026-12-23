import Foundation

/// How far back the statistics page looks: today and the days before it, or everything.
public enum StatisticsSpan: String, Sendable, CaseIterable {
    case today, threeDays, sevenDays, thirtyDays, all

    /// The days one request for "all" covers, below the hub's limit of 366.
    static let window = 365
    static let mostWindows = 20

    /// Today included; nil for "all".
    public var days: Int? {
        switch self {
        case .today: 1
        case .threeDays: 3
        case .sevenDays: 7
        case .thirtyDays: 30
        case .all: nil
        }
    }

    /// From a local midnight to the end of today. "All" starts with its newest window.
    func range(now: Date, zone: TimeZone) -> (from: Date, to: Date, bucket: StatsBucket) {
        let today = Zones.utc.startOfDay(for: Zones.wall(now, zone: zone))
        return (Zones.instant(wall: today.adding(days: 1 - (days ?? Self.window)), zone: zone),
                Zones.instant(wall: today.adding(days: 1), zone: zone),
                self == .today ? .hour : .day)
    }
}

/// What one bar of a chart stands for, which decides its label.
public enum BarUnit: Sendable, Hashable {
    case hour, weekday, day, week, month
}

/// How much a device or a project was used.
public struct Usage: Sendable, Hashable, Identifiable {
    public var name: String
    /// The device's color; nil for a project.
    public var color: String?
    public var jobs: Int
    public var compute: TimeInterval
    /// 0...1 of the compute time of all.
    public var share: Double
    /// Days on which a job of it finished.
    public var activeDays: Int

    public var id: String { name }
}

/// Everything the statistics page shows for one span.
public struct StatisticsModel: Sendable, Hashable {
    public var span: StatisticsSpan
    public var jobs: Int
    public var compute: TimeInterval
    public var success: SuccessFigure
    /// Time saved against the server; nil when nothing was.
    public var saved: SavedTime?
    /// The days the span covers; for "all" those since the first job.
    public var days: Int
    public var activeDays: Int
    /// The day of the first job, for "all".
    public var since: Date?
    /// The day, or today the hour, with the most compute time.
    public var busiest: ChartBar?
    /// Every device that runs jobs, the unused ones too; the busiest first.
    public var devices: [Usage]
    public var projects: [Usage]
    public var chart: ComputeChart
    public var unit: BarUnit
}

public enum Statistics {
    public static func build(_ span: StatisticsSpan, devices stats: Stats, projects: Stats, devices: [Device],
                             now: Date, zone: TimeZone) -> StatisticsModel {
        let colors = Overview.colorsByName(devices)
        var buckets = stats.buckets
        // "All" begins with the first job, not with the empty days of the window before it.
        if span == .all { buckets = Array(buckets.drop { $0.rows.isEmpty }) }
        let bars = Overview.bars(buckets, end: stats.to, bucket: stats.bucket, colors: colors, now: now)
        let (shown, unit) = grouped(bars, span: span, zone: zone)
        let succeeded = stats.totals.reduce(0) { $0 + $1.succeeded }
        let failed = stats.totals.reduce(0) { $0 + $1.failed }
        // A command line can own a job that never got a device; it is not a device to list.
        let runners = stats.totals.filter { row in devices.first { $0.name == row.key }?.runsJobs ?? true }
        let unused = devices.filter(\.runsJobs).map(\.name).filter { name in !stats.totals.contains { $0.key == name } }
        return StatisticsModel(
            span: span,
            jobs: stats.totals.reduce(0) { $0 + $1.jobs },
            compute: stats.totals.reduce(0) { $0 + $1.compute },
            success: SuccessFigure(succeeded: succeeded, counted: succeeded + failed, failed: failed),
            saved: stats.saved.flatMap { $0.time > 0 ? $0 : nil },
            days: span.days ?? buckets.count,
            activeDays: span == .today ? (stats.totals.isEmpty ? 0 : 1) : buckets.count { !$0.rows.isEmpty },
            since: span == .all ? buckets.first?.start : nil,
            busiest: bars.max { $0.total < $1.total }.flatMap { $0.total > 0 ? $0 : nil },
            devices: usage(runners + unused.map { StatsRow(key: $0) }, buckets: stats.buckets, colors: colors),
            projects: usage(projects.totals, buckets: projects.buckets, colors: [:]),
            chart: ComputeChart(bucket: stats.bucket, bars: shown, max: shown.map(\.total).max() ?? 0),
            unit: unit)
    }

    private static func usage(_ rows: [StatsRow], buckets: [StatsSlice], colors: [String: String?]) -> [Usage] {
        var active: [String: Int] = [:]
        for row in buckets.flatMap(\.rows) where row.jobs > 0 { active[row.key, default: 0] += 1 }
        let all = rows.reduce(0) { $0 + $1.compute }
        return rows.map {
            Usage(name: $0.key, color: colors[$0.key] ?? nil, jobs: $0.jobs, compute: $0.compute,
                  share: all > 0 ? $0.compute / all : 0, activeDays: active[$0.key] ?? 0)
        }.sorted { ($1.compute, $1.jobs, $0.name) < ($0.compute, $0.jobs, $1.name) }
    }

    /// A long history has too many days for one bar each: weeks up to half a year, then months.
    private static func grouped(_ bars: [ChartBar], span: StatisticsSpan, zone: TimeZone) -> ([ChartBar], BarUnit) {
        switch span {
        case .today: return (bars, .hour)
        case .threeDays, .sevenDays: return (bars, .weekday)
        case .thirtyDays: return (bars, .day)
        case .all: break
        }
        if bars.count <= 31 { return (bars, .day) }
        let weekly = bars.count <= 183
        var groups: [ChartBar] = []
        var last: Date?
        for bar in bars {
            let day = Zones.wall(bar.start, zone: zone)
            // Weeks start on Monday, as in the overview.
            let start = weekly ? day.adding(days: -((Zones.utc.component(.weekday, from: day) + 5) % 7))
                : Zones.utc.date(from: Zones.utc.dateComponents([.year, .month], from: day))!
            if start == last {
                let i = groups.count - 1
                for segment in bar.segments {
                    if let k = groups[i].segments.firstIndex(where: { $0.device == segment.device }) {
                        groups[i].segments[k].time += segment.time
                    } else {
                        groups[i].segments.append(segment)
                    }
                }
                groups[i].isCurrent = groups[i].isCurrent || bar.isCurrent
            } else {
                groups.append(bar)
                last = start
            }
        }
        // One order in every bar, whichever device was used first in it.
        for i in groups.indices { groups[i].segments.sort { $0.device < $1.device } }
        return (groups, weekly ? .week : .month)
    }

    /// Consecutive answers as one. A median cannot be joined, so it is left out.
    static func joined(_ parts: [Stats]) -> Stats {
        guard parts.count > 1, var all = parts.last else { return parts.first ?? .empty }
        all.from = parts.first?.from
        all.buckets = parts.flatMap(\.buckets)
        var totals: [String: StatsRow] = [:]
        for row in parts.flatMap(\.totals) {
            var sum = totals[row.key] ?? StatsRow(key: row.key)
            sum.jobs += row.jobs
            sum.succeeded += row.succeeded
            sum.failed += row.failed
            sum.cancelled += row.cancelled
            sum.compute += row.compute
            totals[row.key] = sum
        }
        all.totals = totals.values.sorted { $0.key < $1.key }
        let saved = parts.compactMap(\.saved)
        all.saved = saved.last.map {
            SavedTime(baselineTag: $0.baselineTag, jobs: saved.reduce(0) { $0 + $1.jobs }, time: saved.reduce(0) { $0 + $1.time })
        }
        return all
    }
}
