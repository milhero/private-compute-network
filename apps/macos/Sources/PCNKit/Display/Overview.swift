import Foundation

/// Everything the overview page shows, for one period.
public struct OverviewModel: Sendable, Hashable {
    public var jobs: JobsFigure
    public var compute: ComputeFigure
    public var success: SuccessFigure
    /// Time saved against the server; nil hides the figure (no device has the baseline tag, or nothing was saved).
    public var saved: SavedTime?
    /// Jobs running now, the longest running first.
    public var running: [RunningJob]
    /// The next two waiting jobs, oldest first.
    public var next: [Job]
    /// How many jobs wait in all.
    public var waiting: Int
    public var chart: ComputeChart
    /// The last four finished jobs, newest first.
    public var recent: [Job]
}

/// Finished jobs in the period and the difference to the same stretch of the period before.
public struct JobsFigure: Sendable, Hashable {
    public var count: Int
    public var delta: Int
}

public struct ComputeFigure: Sendable, Hashable {
    public var total: TimeInterval
    public var perDevice: [DeviceTime]
}

/// Succeeded out of counted jobs (succeeded and failed; cancelled ones do not count).
public struct SuccessFigure: Sendable, Hashable {
    public var succeeded: Int
    public var counted: Int
    public var failed: Int
}

/// A time for one device, with the device's color name (nil before the hub gave it one).
public struct DeviceTime: Sendable, Hashable {
    public var device: String
    public var color: String?
    public var time: TimeInterval
}

public struct RunningJob: Sendable, Hashable, Identifiable {
    public var job: Job
    public var color: String?
    /// 0...1 of the forecast run time; nil without a forecast.
    public var progress: Double?
    public var remaining: TimeInterval?
    /// The job runs longer than the forecast.
    public var overrun: Bool

    public var id: String { job.id }
}

public struct ComputeChart: Sendable, Hashable {
    public var bucket: StatsBucket
    public var bars: [ChartBar]
    public var max: TimeInterval
}

public struct ChartBar: Sendable, Hashable {
    public var start: Date
    public var segments: [DeviceTime]
    /// The hour or day that is going on now.
    public var isCurrent: Bool

    public var total: TimeInterval { segments.reduce(0) { $0 + $1.time } }
}

public enum Overview {
    public static func build(current: Stats, previous: Stats, jobs: [Job], devices: [Device], now: Date) -> OverviewModel {
        let colors = colorsByName(devices)
        let totals = current.totals
        let succeeded = totals.reduce(0) { $0 + $1.succeeded }
        let failed = totals.reduce(0) { $0 + $1.failed }
        let count = totals.reduce(0) { $0 + $1.jobs }
        let queued = jobs.filter { $0.state == .queued }.sorted { ($0.created ?? .distantFuture) < ($1.created ?? .distantFuture) }
        return OverviewModel(
            jobs: JobsFigure(count: count, delta: count - previous.totals.reduce(0) { $0 + $1.jobs }),
            compute: ComputeFigure(
                total: totals.reduce(0) { $0 + $1.compute },
                perDevice: totals.filter { $0.compute > 0 }.sorted { $0.compute > $1.compute }
                    .map { DeviceTime(device: $0.key, color: colors[$0.key] ?? nil, time: $0.compute) }),
            success: SuccessFigure(succeeded: succeeded, counted: succeeded + failed, failed: failed),
            saved: current.saved.flatMap { $0.time > 0 ? $0 : nil },
            running: jobs.filter(\.state.isActive)
                .sorted { ($0.started ?? .distantFuture) < ($1.started ?? .distantFuture) }
                .map { running($0, color: colors[$0.device ?? ""] ?? nil, now: now) },
            next: Array(queued.prefix(2)),
            waiting: queued.count,
            chart: chart(current, colors: colors, now: now),
            recent: Array(jobs.filter { $0.state.isTerminal && $0.finished != nil }
                .sorted { $0.finished! > $1.finished! }.prefix(4)))
    }

    /// Each device's color by its name.
    static func colorsByName(_ devices: [Device]) -> [String: String?] {
        var colors: [String: String?] = [:]
        for device in devices where colors[device.name] == nil { colors[device.name] = device.color }
        return colors
    }

    private static func running(_ job: Job, color: String?, now: Date) -> RunningJob {
        guard let forecast = job.forecast, forecast > 0, let elapsed = job.elapsed(at: now) else {
            return RunningJob(job: job, color: color, progress: nil, remaining: nil, overrun: false)
        }
        let overrun = elapsed >= forecast
        return RunningJob(job: job, color: color, progress: min(1, elapsed / forecast),
                          remaining: overrun ? nil : forecast - elapsed, overrun: overrun)
    }

    private static func chart(_ stats: Stats, colors: [String: String?], now: Date) -> ComputeChart {
        let bars = bars(stats.buckets, end: stats.to, bucket: stats.bucket, colors: colors, now: now)
        return ComputeChart(bucket: stats.bucket, bars: bars, max: bars.map(\.total).max() ?? 0)
    }

    static func bars(_ buckets: [StatsSlice], end: Date?, bucket: StatsBucket, colors: [String: String?], now: Date) -> [ChartBar] {
        buckets.indices.map { i in
            let start = buckets[i].start
            let end = i + 1 < buckets.count ? buckets[i + 1].start
                : end ?? start.addingTimeInterval(bucket == .hour ? 3600 : 86400)
            return ChartBar(
                start: start,
                segments: buckets[i].rows.filter { $0.compute > 0 }
                    .map { DeviceTime(device: $0.key, color: colors[$0.key] ?? nil, time: $0.compute) },
                isCurrent: start <= now && now < end)
        }
    }
}
