import Foundation

/// Jobs on one device, or (with `device` nil) the jobs that wait for one.
public struct JobGroup: Sendable, Hashable, Identifiable {
    public var device: String?
    public var color: String?
    public var jobs: [Job]

    public var id: String { device ?? "" }
}

public enum JobsPage {
    /// Running and assigned jobs per device in device order, then every waiting job, oldest first.
    public static func build(jobs: [Job], devices: [Device]) -> [JobGroup] {
        let colors = Overview.colorsByName(devices)
        let order = devices.map(\.name)
        func rank(_ name: String) -> Int { order.firstIndex(of: name) ?? Int.max }
        let active = Dictionary(grouping: jobs.filter { $0.state.isActive && $0.device != nil }, by: { $0.device! })
        var groups = active.keys
            .sorted { rank($0) != rank($1) ? rank($0) < rank($1) : $0.localizedCaseInsensitiveCompare($1) == .orderedAscending }
            .map { name in
                JobGroup(device: name, color: colors[name] ?? nil, jobs: active[name]!.sorted {
                    ($0.started ?? .distantFuture, $0.created ?? .distantFuture) < ($1.started ?? .distantFuture, $1.created ?? .distantFuture)
                })
            }
        let waiting = jobs.filter { $0.state == .queued }.sorted { ($0.created ?? .distantFuture) < ($1.created ?? .distantFuture) }
        if !waiting.isEmpty { groups.append(JobGroup(device: nil, color: nil, jobs: waiting)) }
        return groups
    }
}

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

/// The filters above the history table.
public struct HistoryFilter: Sendable, Hashable {
    public var project: String?
    public var device: String?
    public var state: JobState?
    public var range: HistoryRange

    public static let standard = HistoryFilter(range: .week)

    public init(project: String? = nil, device: String? = nil, state: JobState? = nil, range: HistoryRange) {
        self.project = project
        self.device = device
        self.state = state
        self.range = range
    }

    public func query(now: Date, zone: TimeZone, before: String?, pageSize: Int) -> JobQuery {
        let today = Zones.utc.startOfDay(for: Zones.wall(now, zone: zone))
        let since: Date? = switch range {
        case .today: Zones.instant(wall: today, zone: zone)
        case .threeDays: Zones.instant(wall: today.adding(days: -2), zone: zone)
        case .week: Zones.instant(wall: today.adding(days: -6), zone: zone)
        case .month: Zones.instant(wall: today.adding(days: -29), zone: zone)
        case .all: nil
        }
        return JobQuery(state: state, project: project, device: device, since: since, before: before, limit: pageSize)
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

/// A project over the last 30 days: its latest runs, how often it succeeds, and how fast on each device.
public struct ProjectSummary: Sendable, Hashable, Identifiable {
    public var project: String
    public var lastRuns: [Job]
    public var succeeded: Int
    public var failed: Int
    /// The job whose runs are compared: the one most devices ran, then the most frequent.
    public var compared: String?
    /// The median run time of that job per device, fastest first; only succeeded runs count.
    public var medianByDevice: [DeviceTime]
    /// The fastest device, once at least two devices ran that job.
    public var fastest: String?
    public var lastActivity: Date?

    public var id: String { project }

    /// Succeeded out of succeeded and failed; nil when neither happened.
    public var successShare: Double? {
        succeeded + failed == 0 ? nil : Double(succeeded) / Double(succeeded + failed)
    }
}

public enum ProjectsPage {
    public static let days = 30
    public static let lastRunsShown = 5

    public static func build(jobs: [Job], devices: [Device]) -> [ProjectSummary] {
        let colors = Overview.colorsByName(devices)
        let byProject = Dictionary(grouping: jobs.filter { !$0.spec.project.isEmpty }, by: \.spec.project)
        return byProject.map { project, jobs in
            let finished = jobs.filter(\.state.isTerminal)
                .sorted { ($0.finished ?? $0.created ?? .distantPast) > ($1.finished ?? $1.created ?? .distantPast) }
            var byJob: [String: [String: [TimeInterval]]] = [:]
            for job in jobs where job.state == .succeeded {
                guard let device = job.device, let run = job.runTime ?? job.finished.flatMap(job.elapsed(at:)) else { continue }
                byJob[job.spec.name, default: [:]][device, default: []].append(run)
            }
            let compared = byJob.min { a, b in
                let left = (-a.value.count, -a.value.values.joined().count, a.key)
                return left < (-b.value.count, -b.value.values.joined().count, b.key)
            }
            let medians = (compared?.value ?? [:]).map { DeviceTime(device: $0.key, color: colors[$0.key] ?? nil, time: median($0.value)) }
                .sorted { ($0.time, $0.device) < ($1.time, $1.device) }
            return ProjectSummary(
                project: project, lastRuns: Array(finished.prefix(lastRunsShown)),
                succeeded: jobs.filter { $0.state == .succeeded }.count, failed: jobs.filter(\.state.isFailure).count,
                compared: compared?.key, medianByDevice: medians, fastest: medians.count >= 2 ? medians[0].device : nil,
                lastActivity: jobs.compactMap { $0.finished ?? $0.started ?? $0.created }.max())
        }
        .sorted { ($0.lastActivity ?? .distantPast, $1.project) > ($1.lastActivity ?? .distantPast, $0.project) }
    }

    static func median(_ values: [TimeInterval]) -> TimeInterval {
        let sorted = values.sorted()
        guard !sorted.isEmpty else { return 0 }
        let mid = sorted.count / 2
        return sorted.count % 2 == 1 ? sorted[mid] : (sorted[mid - 1] + sorted[mid]) / 2
    }
}
