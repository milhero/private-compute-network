import Foundation
import Testing
@testable import PCNKit

/// A backend that counts what the window asks and answers from lists the test sets.
actor CountingBackend: Backend {
    private(set) var jobQueries: [JobQuery] = []
    private(set) var statsAsked: [(from: Date, to: Date, bucket: StatsBucket, zone: String)] = []
    private(set) var loadAsked = 0
    var pages: [[Job]] = []
    var failNext = false
    /// How many of the next statistics have a job.
    var windowsWithJobs = 0

    func set(windowsWithJobs: Int) { self.windowsWithJobs = windowsWithJobs }
    func set(pages: [[Job]]) { self.pages = pages }
    func failOnce() { failNext = true }

    func status() async throws -> LocalStatus { throw BackendError.agentUnreachable }
    func devices() async throws -> [Device] { [] }
    func jobs() async throws -> [Job] { [] }
    func setPause(device: String, mode: PauseMode) async throws -> Device? { nil }
    func wake(device: String) async throws {}
    nonisolated func liveUpdates() -> AsyncThrowingStream<LiveUpdate, any Error> {
        AsyncThrowingStream { $0.finish() }
    }

    func jobs(_ query: JobQuery) async throws -> [Job] {
        jobQueries.append(query)
        if failNext {
            failNext = false
            throw BackendError.hubUnreachable
        }
        return pages.isEmpty ? [] : pages.removeFirst()
    }

    func stats(from: Date, to: Date, bucket: StatsBucket, timeZone: String, group: StatsGroup) async throws -> Stats {
        statsAsked.append((from, to, bucket, timeZone))
        guard windowsWithJobs > 0, group == .device else { return Stats() }
        windowsWithJobs -= 1
        return Stats(totals: [StatsRow(key: "pc", jobs: 1)])
    }

    func load(minutes: Int) async throws -> LoadHistory {
        loadAsked += 1
        return LoadHistory(minutes: minutes)
    }
}

/// A clock the test moves by hand.
@MainActor
final class TestClock {
    var now = Date(timeIntervalSince1970: 1_800_000_000)
}

@MainActor
@Suite("Page data")
struct PageDataTests {
    let backend = CountingBackend()
    let clock = TestClock()
    let berlin = TimeZone(identifier: "Europe/Berlin")!

    private func data() -> PageData {
        let time = clock
        return PageData(backend: backend, zone: berlin, clock: { time.now })
    }

    @Test func answersAreKeptForHalfAMinute() async throws {
        let data = data()
        let query = JobQuery(limit: 20)
        _ = try await data.jobs(query)
        _ = try await data.jobs(query)
        #expect(await backend.jobQueries.count == 1)
        clock.now += 31
        _ = try await data.jobs(query)
        #expect(await backend.jobQueries.count == 2)
    }

    @Test func differentQueriesAreAskedApart() async throws {
        let data = data()
        _ = try await data.jobs(JobQuery(limit: 20))
        _ = try await data.jobs(JobQuery(project: "web", limit: 20))
        #expect(await backend.jobQueries.count == 2)
    }

    @Test func invalidatingForgetsTheAnswersAndTellsThePages() async throws {
        let data = data()
        _ = try await data.load()
        let before = data.revision
        data.invalidate()
        _ = try await data.load()
        #expect(await backend.loadAsked == 2)
        #expect(data.revision == before + 1)
    }

    @Test func aFailedAnswerIsNotKept() async throws {
        let data = data()
        await backend.failOnce()
        await #expect(throws: BackendError.self) { try await data.jobs(JobQuery(limit: 20)) }
        _ = try await data.jobs(JobQuery(limit: 20))
        #expect(await backend.jobQueries.count == 2)
    }

    @Test func statsAskForThePeriodAndTheStretchBefore() async throws {
        let data = data()
        _ = try await data.stats(.today, now: clock.now)
        let range = PeriodRange.for(.today, now: clock.now, zone: berlin)
        let asked = await backend.statsAsked
        #expect(asked.count == 2)
        #expect(asked.contains { $0.from == range.from && $0.to == range.to && $0.bucket == .hour && $0.zone == "Europe/Berlin" })
        #expect(asked.contains { $0.from == range.previousFrom && $0.to == range.previousTo })
    }

    @Test func allJobsAreReadPageByPage() async throws {
        let first = (0..<1000).map { Job(id: "j\($0)") }
        await backend.set(pages: [first, [Job(id: "x1"), Job(id: "x2")]])
        let data = data()
        let since = clock.now - 86_400
        let jobs = try await data.allJobs(since: since)
        #expect(jobs.count == 1002)
        let queries = await backend.jobQueries
        #expect(queries.count == 2)
        #expect(queries[1].before == "j999")
        #expect(queries.allSatisfy { $0.since == since && $0.limit == 1000 })
    }

    @Test func allJobsStopAtTheMost() async throws {
        let page = (0..<1000).map { Job(id: "j\($0)") }
        await backend.set(pages: [page, page, page])
        let jobs = try await data().allJobs(since: clock.now, max: 2000)
        #expect(jobs.count == 2000)
        #expect(await backend.jobQueries.count == 2)
    }

    @Test func allGoesBackUntilAYearWithoutJobs() async throws {
        await backend.set(windowsWithJobs: 2)
        let all = try await data().statistics(.all, now: clock.now)
        #expect(all.devices.totals.map(\.jobs) == [2])
        // Three questions for the devices, one for the projects; the years follow on each other.
        let asked = await backend.statsAsked
        #expect(asked.count == 4)
        let starts = Set(asked.map(\.from)), ends = Set(asked.map(\.to))
        #expect(starts.count == 3 && ends.subtracting(starts).count == 1)
        #expect(asked.allSatisfy { $0.to.timeIntervalSince($0.from) <= 366 * 86400 })
    }

    @Test func aSpanAsksOncePerGroup() async throws {
        await backend.set(windowsWithJobs: 5)
        _ = try await data().statistics(.sevenDays, now: clock.now)
        #expect(await backend.statsAsked.count == 2)
    }
}
