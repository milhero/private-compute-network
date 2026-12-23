import Foundation
import Observation

/// What the window's pages load beyond the live state: statistics, load curves and job lists.
/// Answers are kept for half a minute, so switching pages does not ask the hub again; a
/// finished job drops them, and the pages load again.
@MainActor
@Observable
public final class PageData {
    public static let fresh: TimeInterval = 30
    /// The most jobs `allJobs(since:)` reads.
    public static let mostJobs = 10_000

    @ObservationIgnored public let backend: any Backend
    @ObservationIgnored public let zone: TimeZone
    /// Goes up whenever the kept answers are dropped; a page loads again when it changes.
    public private(set) var revision = 0

    @ObservationIgnored private let clock: () -> Date
    @ObservationIgnored private var cache: [String: Entry] = [:]
    @ObservationIgnored private var serial = 0
    @ObservationIgnored private var pending: Task<Void, Never>?

    private struct Entry {
        let at: Date
        let id: Int
        let task: Any
    }

    public init(backend: any Backend, zone: TimeZone = .current, clock: @escaping () -> Date = Date.init) {
        self.backend = backend
        self.zone = zone
        self.clock = clock
    }

    /// Forgets every answer; the next request asks the hub.
    public func invalidate() {
        pending?.cancel()
        pending = nil
        cache.removeAll()
        revision += 1
    }

    /// A job finished. Several often finish within moments, so the pages load again once for all.
    public func dataChanged(after delay: Duration = .seconds(2)) {
        guard pending == nil else { return }
        pending = Task { [weak self] in
            try? await Task.sleep(for: delay)
            guard !Task.isCancelled else { return }
            self?.pending = nil
            self?.invalidate()
        }
    }

    /// The period's statistics by device, and those of the same stretch of the period before.
    public func stats(_ period: Period, now: Date) async throws -> (current: Stats, previous: Stats) {
        let range = PeriodRange.for(period, now: now, zone: zone)
        let zoneName = Zones.iana(zone)
        let key = "\(period.rawValue):\(range.from.timeIntervalSince1970)"
        let backend = backend
        async let current = cached("stats:" + key) {
            try await backend.stats(from: range.from, to: range.to, bucket: range.bucket, timeZone: zoneName, group: .device)
        }
        async let previous = cached("previous:" + key) {
            try await backend.stats(from: range.previousFrom, to: range.previousTo, bucket: range.bucket, timeZone: zoneName, group: .device)
        }
        return try await (current, previous)
    }

    /// What each device and each project did in a span of days. The hub answers for a year at most,
    /// so "all" goes back year by year until one without a job.
    public func statistics(_ span: StatisticsSpan, now: Date) async throws -> (devices: Stats, projects: Stats) {
        let range = span.range(now: now, zone: zone)
        let zoneName = Zones.iana(zone)
        let backend = backend, zone = zone
        func load(_ group: StatsGroup) async throws -> Stats {
            try await cached("statistics:\(span.rawValue):\(group.rawValue):\(range.to.timeIntervalSince1970)") {
                var parts: [Stats] = []
                var (from, to) = (range.from, range.to)
                repeat {
                    let part = try await backend.stats(from: from, to: to, bucket: range.bucket, timeZone: zoneName, group: group)
                    parts.insert(part, at: 0)
                    to = from
                    from = Zones.instant(wall: Zones.wall(from, zone: zone).adding(days: -StatisticsSpan.window), zone: zone)
                } while span == .all && !parts[0].totals.isEmpty && parts.count < StatisticsSpan.mostWindows
                return Statistics.joined(parts)
            }
        }
        async let devices = load(.device)
        async let projects = load(.project)
        return try await (devices, projects)
    }

    /// Every device's load over the last hour, for the sidebar's curves.
    public func load() async throws -> LoadHistory {
        let backend = backend
        return try await cached("load") { try await backend.load(minutes: Sidebar.curveMinutes) }
    }

    /// What a device measured over a span, for its page.
    public func measurements(_ device: String, _ span: DeviceSpan) async throws -> DeviceMeasurements {
        let backend = backend
        return try await cached("measured:\(span):\(device)") {
            try await backend.measurements(device: device, hours: span.hours, values: DevicePage.values)
        }
    }

    public func jobs(_ query: JobQuery) async throws -> [Job] {
        let backend = backend
        let key = "jobs:" + query.queryItems.map { "\($0.name)=\($0.value ?? "")" }.joined(separator: "&")
        return try await cached(key) { try await backend.jobs(query) }
    }

    /// Every job created since `since`, page by page, the newest `max` at most.
    public func allJobs(since: Date, max: Int = mostJobs) async throws -> [Job] {
        let backend = backend
        return try await cached("all:\(since.timeIntervalSince1970):\(max)") {
            var all: [Job] = []
            var before: String?
            while all.count < max {
                let page = try await backend.jobs(JobQuery(since: since, before: before, limit: 1000))
                all += page.prefix(max - all.count)
                guard page.count == 1000, let last = page.last else { break }
                before = last.id
            }
            return all
        }
    }

    private func cached<T: Sendable>(_ key: String, _ load: @escaping @Sendable () async throws -> T) async throws -> T {
        let now = clock()
        // Answers that went stale are dropped, so browsing many days does not keep them all.
        cache = cache.filter { now.timeIntervalSince($0.value.at) < Self.fresh && now >= $0.value.at }
        let task: Task<T, any Error>
        let id: Int
        if let kept = cache[key], let keptTask = kept.task as? Task<T, any Error> {
            (task, id) = (keptTask, kept.id)
        } else {
            serial += 1
            (task, id) = (Task { try await load() }, serial)
            cache[key] = Entry(at: now, id: id, task: task)
        }
        do {
            return try await task.value
        } catch {
            // A failed answer is not kept: the next request tries again.
            if cache[key]?.id == id { cache[key] = nil }
            throw error
        }
    }
}
