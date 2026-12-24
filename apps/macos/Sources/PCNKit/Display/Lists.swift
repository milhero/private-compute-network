import Foundation

public enum HistoryRange: String, Sendable, CaseIterable, Codable {
    case today, threeDays, week, month, all

    /// The range that covers a span of the statistics.
    public init(_ span: StatisticsSpan) {
        self = switch span {
        case .today: .today
        case .threeDays: .threeDays
        case .sevenDays: .week
        case .thirtyDays: .month
        case .all: .all
        }
    }
}

/// How a job ended, as the history filters it.
public enum Outcome: String, Sendable, CaseIterable {
    case succeeded, failed, cancelled
}

/// The filters above the history; a filter that is nil lets everything through.
public struct HistoryFilter: Sendable, Hashable {
    public var project: String?
    public var device: String?
    public var outcome: Outcome?
    public var range: HistoryRange

    public static let standard = HistoryFilter(range: .week)

    public init(project: String? = nil, device: String? = nil, outcome: Outcome? = nil, range: HistoryRange) {
        self.project = project
        self.device = device
        self.outcome = outcome
        self.range = range
    }

    /// The history holds what is over; what runs or waits is on the page "Now".
    private var states: [JobState] {
        switch outcome {
        case .succeeded: [.succeeded]
        case .failed: [.failed, .timedOut, .lost]
        case .cancelled: [.cancelled]
        case nil: [.succeeded, .failed, .timedOut, .lost, .cancelled]
        }
    }

    public func query(now: Date, zone: TimeZone, before: String?, pageSize: Int) -> JobQuery {
        let span: StatisticsSpan = switch range {
        case .today: .today
        case .threeDays: .threeDays
        case .week: .sevenDays
        case .month: .thirtyDays
        case .all: .all
        }
        return JobQuery(states: states, project: project, device: device, since: Self.since(span, now: now, zone: zone),
                        before: before, limit: pageSize)
    }

    /// The first day of a span of the statistics; nil for "all".
    public static func since(_ span: StatisticsSpan, now: Date, zone: TimeZone) -> Date? {
        span.days.map { days in
            let today = Zones.utc.startOfDay(for: Zones.wall(now, zone: zone))
            return Zones.instant(wall: today.adding(days: 1 - days), zone: zone)
        }
    }
}

/// A line of the history table; the duration is the run phase when the hub sent it.
public struct HistoryRow: Sendable, Hashable, Identifiable {
    public var job: Job
    public var start: Date?
    public var duration: TimeInterval?

    public var id: String { job.id }
}

public enum HistoryPage {
    public static func rows(_ jobs: [Job], now: Date) -> [HistoryRow] {
        jobs.map { HistoryRow(job: $0, start: $0.started, duration: $0.runTime ?? $0.elapsed(at: now)) }
    }

    /// The job the next page continues after; nil when this page was the last.
    public static func nextBefore(_ page: [Job], pageSize: Int) -> String? {
        page.count >= pageSize && !page.isEmpty ? page.last?.id : nil
    }
}

/// The pages of a long list, numbered from 1.
public enum Pages {
    public static func count(rows: Int, size: Int) -> Int { max(1, (rows + size - 1) / size) }

    /// The numbers to offer, nil for a gap: the first and the last page and the ones around the
    /// open page. Always seven when there are more, so the row does not move under the pointer.
    public static func numbers(_ page: Int, of count: Int) -> [Int?] {
        if count <= 7 { return Array(1...count) }
        if page <= 4 { return [1, 2, 3, 4, 5, nil, count] }
        if page >= count - 3 { return [1, nil, count - 4, count - 3, count - 2, count - 1, count] }
        return [1, nil, page - 1, page, page + 1, nil, count]
    }
}

/// A project in a span of days: its latest runs, how often it succeeds, and how long `compared`
/// takes on each device.
public struct ProjectSummary: Sendable, Hashable, Identifiable {
    public var project: String
    /// The finished jobs.
    public var runs: Int
    public var lastRuns: [Job]
    public var succeeded: Int
    public var failed: Int
    /// The time the finished jobs computed.
    public var compute: TimeInterval
    /// The job whose runs are compared: the one most devices ran, then the most frequent.
    public var compared: String?
    /// The median run time of that job over all devices.
    public var typical: TimeInterval?
    /// The same per device, fastest first; only succeeded runs count.
    public var medianByDevice: [DeviceTime]
    /// The device with the shortest median; nil when only one ran the job.
    public var fastest: String?
    public var lastActivity: Date?

    public var id: String { project }

    /// Succeeded out of succeeded and failed; nil when neither happened.
    public var successShare: Double? {
        succeeded + failed == 0 ? nil : Double(succeeded) / Double(succeeded + failed)
    }
}

public enum ProjectsPage {
    public static let lastRunsShown = 5

    /// The projects with a finished job, the one used last first.
    public static func build(jobs: [Job]) -> [ProjectSummary] {
        let byProject = Dictionary(grouping: jobs.filter { !$0.spec.project.isEmpty }, by: \.spec.project)
        return byProject.map { summary($0.key, $0.value) }
            .filter { $0.runs > 0 }
            .sorted { ($0.lastActivity ?? .distantPast, $1.project) > ($1.lastActivity ?? .distantPast, $0.project) }
    }

    private static func summary(_ project: String, _ jobs: [Job]) -> ProjectSummary {
        let finished = jobs.filter(\.state.isTerminal)
            .sorted { ($0.finished ?? $0.created ?? .distantPast) > ($1.finished ?? $1.created ?? .distantPast) }
        var byJob: [String: [String: [TimeInterval]]] = [:]
        for job in jobs where job.state == .succeeded {
            guard let device = job.device, let run = ran(job) else { continue }
            byJob[job.spec.name, default: [:]][device, default: []].append(run)
        }
        let compared = byJob.min { a, b in
            let left = (-a.value.count, -a.value.values.joined().count, a.key)
            return left < (-b.value.count, -b.value.values.joined().count, b.key)
        }
        let medians = (compared?.value ?? [:]).map { DeviceTime(device: $0.key, time: median($0.value)) }
            .sorted { ($0.time, $0.device) < ($1.time, $1.device) }
        return ProjectSummary(
            project: project, runs: finished.count, lastRuns: Array(finished.prefix(lastRunsShown)),
            succeeded: jobs.count { $0.state == .succeeded }, failed: jobs.count(where: \.state.isFailure),
            compute: finished.reduce(0) { $0 + (ran($1) ?? 0) },
            compared: compared?.key, typical: compared.map { median($0.value.values.flatMap(\.self)) },
            medianByDevice: medians, fastest: medians.count >= 2 ? medians[0].device : nil,
            lastActivity: jobs.compactMap { $0.finished ?? $0.started ?? $0.created }.max())
    }

    /// How long a finished job computed.
    private static func ran(_ job: Job) -> TimeInterval? {
        job.runTime ?? job.finished.flatMap(job.elapsed(at:))
    }

    static func median(_ values: [TimeInterval]) -> TimeInterval {
        let sorted = values.sorted()
        guard !sorted.isEmpty else { return 0 }
        let mid = sorted.count / 2
        return sorted.count % 2 == 1 ? sorted[mid] : (sorted[mid - 1] + sorted[mid]) / 2
    }
}
