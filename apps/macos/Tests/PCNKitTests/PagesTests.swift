import Foundation
import Testing
@testable import PCNKit

/// Builds jobs and devices for the page tests, like `Make` in the Windows tests.
enum Make {
    static let berlin = TimeZone(identifier: "Europe/Berlin")!
    static let now = at("2026-12-18T19:24:00+01:00")

    static func at(_ text: String) -> Date { RFC3339.parse(text)! }

    static func device(_ name: String, online: Bool = true, seen: Bool = true, cpu: Double = 0) -> Device {
        var d = Device(name: name)
        d.roles = ["agent"]
        d.online = online
        d.lastSeen = seen ? now.addingTimeInterval(-60) : nil
        d.load.cpuPercent = cpu
        return d
    }

    /// Times are minutes from `now`; nil leaves the time out.
    static func job(_ id: String, _ state: JobState, device: String? = nil, project: String = "web-shop", name: String = "tests",
                    started: Double? = nil, finished: Double? = nil, created: Double? = nil,
                    forecast: TimeInterval? = nil, run: TimeInterval? = nil, waiting: Reason? = nil) -> Job {
        var j = Job(id: id)
        j.state = state
        j.device = device
        j.spec.project = project
        j.spec.name = name
        j.created = now.addingTimeInterval(60 * (created ?? started.map { $0 - 0.5 } ?? -1))
        j.started = started.map { now.addingTimeInterval(60 * $0) }
        j.finished = finished.map { now.addingTimeInterval(60 * $0) }
        j.forecast = forecast
        j.runTime = run
        j.waitingReason = waiting
        j.waiting = waiting?.code
        return j
    }
}

@Suite("Days and hours")
struct ZonesTests {
    @Test func aDayRunsFromMidnightToMidnight() {
        let day = Zones.day(Make.now, zone: Make.berlin)
        #expect(day.start == Make.at("2026-12-18T00:00:00+01:00"))
        #expect(day.end == Make.at("2026-12-19T00:00:00+01:00"))
    }

    @Test func aDaylightSavingDayHas23Hours() {
        let day = Zones.day(Make.at("2026-03-29T12:00:00+02:00"), zone: Make.berlin)
        #expect(day.start == Make.at("2026-03-29T00:00:00+01:00"))
        #expect(day.end == Make.at("2026-03-30T00:00:00+02:00"))
        #expect(day.end.timeIntervalSince(day.start) == 23 * 3600)
    }

    @Test func zonesGoToTheHubAsIanaNames() {
        #expect(Zones.iana(Make.berlin) == "Europe/Berlin")
        #expect(Zones.iana(TimeZone(identifier: "UTC")!) == "UTC")
        #expect(Zones.iana(.gmt) == "UTC")
    }

    @Test(arguments: [
        ("2026-10-25T02:30:00+02:00", "2026-10-25T02:00:00+02:00", "2026-10-25T02:00:00+01:00"),
        ("2026-10-25T02:30:00+01:00", "2026-10-25T02:00:00+01:00", "2026-10-25T03:00:00+01:00"),
        ("2026-03-29T01:30:00+01:00", "2026-03-29T01:00:00+01:00", "2026-03-29T03:00:00+02:00"),
    ])
    func fullHoursAroundAClockChange(at: String, floor: String, ceil: String) {
        #expect(Zones.floorHour(Make.at(at), zone: Make.berlin) == Make.at(floor))
        #expect(Zones.ceilHour(Make.at(at), zone: Make.berlin) == Make.at(ceil))
    }

    @Test func aSkippedTimeMovesToTheFirstMinuteAfterIt() {
        // 02:30 does not exist on the night the clocks go forward; a repeated 02:30 is its first time.
        #expect(Zones.instant(year: 2026, month: 3, day: 29, hour: 2, minute: 30, zone: Make.berlin) == Make.at("2026-03-29T03:00:00+02:00"))
        #expect(Zones.instant(year: 2026, month: 10, day: 25, hour: 2, minute: 30, zone: Make.berlin) == Make.at("2026-10-25T02:30:00+02:00"))
    }
}

@Suite("Jobs, history and projects")
struct ListPagesTests {
    @Test func filterBecomesAQuery() {
        let q = HistoryFilter(project: "web-shop", device: "pc", outcome: .failed, range: .week)
            .query(now: Make.now, zone: Make.berlin, before: "j-9", pageSize: 50)
        #expect(q.project == "web-shop")
        #expect(q.device == "pc")
        #expect(q.states == [.failed, .timedOut, .lost])
        #expect(q.before == "j-9")
        #expect(q.limit == 50)
        #expect(q.since == Make.at("2026-12-12T00:00:00+01:00"))
        #expect(q.until == nil)
        #expect(HistoryFilter(range: .all).query(now: Make.now, zone: Make.berlin, before: nil, pageSize: 50).since == nil)
        #expect(HistoryFilter(range: .today).query(now: Make.now, zone: Make.berlin, before: nil, pageSize: 50).since == Make.at("2026-12-18T00:00:00+01:00"))
        #expect(HistoryFilter.standard.range == .week)
    }

    /// What runs or waits is on the page "Now", not in the history.
    @Test func theHistoryHoldsWhatIsOver() {
        let q = HistoryFilter.standard.query(now: Make.now, zone: Make.berlin, before: nil, pageSize: 50)
        #expect(q.states.count == 5 && q.states.allSatisfy(\.isTerminal))
    }

    @Test func rowsUseTheRunTimeAndPagesContinueAfterTheLast() {
        let page = [
            Make.job("a", .succeeded, device: "pc", started: -30, finished: -10, run: 18 * 60),
            Make.job("b", .failed, device: "pc", started: -50, finished: -45),
            Make.job("c", .running, device: "pc", started: -4),
        ]
        let durations: [TimeInterval?] = HistoryPage.rows(page, now: Make.now).map(\.duration)
        #expect(durations == [1080, 300, 240])
        #expect(HistoryPage.nextBefore(page, pageSize: 3) == "c")
        #expect(HistoryPage.nextBefore(page, pageSize: 50) == nil)
        #expect(HistoryPage.nextBefore([], pageSize: 0) == nil)
    }

    @Test(arguments: [
        (1, 1, "1"), (3, 7, "1 2 3 4 5 6 7"), (1, 8, "1 2 3 4 5 - 8"), (4, 12, "1 2 3 4 5 - 12"), (5, 12, "1 - 4 5 6 - 12"),
        (8, 12, "1 - 7 8 9 - 12"), (9, 12, "1 - 8 9 10 11 12"), (12, 12, "1 - 8 9 10 11 12"),
    ])
    func pageNumbersKeepTheirPlace(page: Int, count: Int, expected: String) {
        #expect(Pages.numbers(page, of: count).map { $0.map(String.init) ?? "-" }.joined(separator: " ") == expected)
    }

    @Test func pagesTellWhichRowsShow() throws {
        let de = try Catalog.texts("de")
        #expect([0, 20, 21, 147].map { Pages.count(rows: $0, size: 20) } == [1, 1, 2, 8])
        #expect(de.pageRange(2, size: 20, rows: 147, more: false) == "21 bis 40 von 147")
        #expect(de.pageRange(8, size: 20, rows: 147, more: false) == "141 bis 147 von 147")
        #expect(de.pageRange(50, size: 20, rows: 1000, more: true) == "981 bis 1.000 von mehr als 1.000")
    }

    @Test(arguments: [
        ("0.3.0", "0.3.0"), ("v0.3.0", "0.3.0"), ("0.3.0-4-g1a2b3c4", "0.3.0 (1a2b3c4)"), ("0.3.0-4-g1a2b3c4-dirty", "0.3.0 (1a2b3c4, dirty)"),
        ("0.3.0-dirty", "0.3.0 (dirty)"), ("6559c8c", "6559c8c"), ("dev", "dev"),
    ])
    func versionsReadAsPeopleSayThem(built: String, shown: String) {
        #expect(Texts.version(built) == shown)
    }

    @Test func projectsCompareDevicesByMedian() {
        let jobs = [
            Make.job("1", .succeeded, device: "pc", started: -100, finished: -90, run: 8 * 60),
            Make.job("2", .succeeded, device: "pc", started: -80, finished: -70, run: 10 * 60),
            Make.job("3", .succeeded, device: "pc", started: -60, finished: -50, run: 12 * 60),
            Make.job("4", .succeeded, device: "vps", started: -40, finished: -20, run: 20 * 60),
            Make.job("5", .failed, device: "vps", started: -15, finished: -14),
            Make.job("6", .succeeded, device: "pc", project: "mobile-app", started: -300, finished: -200, run: 100 * 60),
            Make.job("7", .cancelled, device: "pc", project: "mobile-app", started: -190, finished: -189),
        ]
        let p = ProjectsPage.build(jobs: jobs)
        #expect(p.map(\.project) == ["web-shop", "mobile-app"])
        let wp = p[0]
        #expect(wp.runs == 5 && wp.succeeded == 4 && wp.failed == 1)
        #expect(wp.typical == 660)
        #expect(wp.compute == 51 * 60)
        #expect(abs((wp.successShare ?? 0) - 0.8) < 0.001)
        #expect(wp.medianByDevice.map(\.device) == ["pc", "vps"])
        let medians: [TimeInterval] = wp.medianByDevice.map(\.time)
        #expect(medians == [600, 1200])
        #expect(wp.fastest == "pc")
        #expect(wp.lastRuns.map(\.id) == ["5", "4", "3", "2", "1"])
        #expect(p[1].fastest == nil)
        #expect(p[1].successShare == 1)
    }

    @Test func onlyRunsOfTheSameJobAreCompared() {
        let jobs = [
            Make.job("1", .succeeded, device: "pc", name: "tests", started: -100, finished: -90, run: 600),
            Make.job("2", .succeeded, device: "vps", name: "tests", started: -80, finished: -60, run: 1200),
            Make.job("3", .succeeded, device: "vps", name: "lint", started: -50, finished: -49, run: 30),
            Make.job("4", .succeeded, device: "vps", name: "lint", started: -40, finished: -39, run: 30),
            Make.job("5", .succeeded, device: "vps", name: "lint", started: -30, finished: -29, run: 30),
        ]
        let p = ProjectsPage.build(jobs: jobs)
        #expect(p.single?.compared == "tests")
        #expect(p.single?.medianByDevice.map(\.device) == ["pc", "vps"])
        #expect(p.single?.fastest == "pc")
    }

    @Test func aProjectWithoutFinishedRunsIsNotListed() {
        #expect(ProjectsPage.build(jobs: [Make.job("q", .queued)]).isEmpty)
        let cancelled = ProjectsPage.build(jobs: [Make.job("c", .cancelled, started: -5, finished: -4)])
        #expect(cancelled.single?.successShare == nil)
        #expect(cancelled.single?.typical == nil)
    }
}

@Suite("Loads that overtake each other")
struct LatestTests {
    @Test func onlyTheNewestLoadIsShown() {
        let latest = Latest()
        let month = latest.next()
        let week = latest.next()
        #expect(!latest.isCurrent(month))
        #expect(latest.isCurrent(week))
    }
}

@Suite("A long log")
struct LogBufferTests {
    @Test func manyPiecesAreDrawnOnceAndOnlyTheEndIsKept() throws {
        let log = LogBuffer(limit: 1000)
        for i in 0..<5000 { log.append("line \(i)\n") }
        let text = try #require(log.take())
        #expect((1...1000).contains(text.utf8.count))
        #expect(text.hasPrefix("line "))
        #expect(text.hasSuffix("line 4999\n"))
        #expect(log.take() == nil)
    }

    @Test func aLineLongerThanTheLimitIsCut() {
        let log = LogBuffer(limit: 1000)
        log.append(String(repeating: "x", count: 3000))
        #expect(log.take()?.utf8.count == 1000)
        log.append("y")
        #expect(log.take()?.hasSuffix("xy") == true)
    }

    @Test func aCutNeverSplitsALetter() {
        let log = LogBuffer(limit: 10)
        log.append(String(repeating: "ä", count: 20))
        let text = log.take() ?? ""
        #expect(!text.contains("\u{FFFD}"))
        #expect(text.utf8.count <= 10)
    }

    @Test func anEmptyLogStaysEmpty() {
        let log = LogBuffer(limit: 1000)
        #expect(log.take() == nil)
        #expect(log.isEmpty)
        log.append("a")
        log.clear()
        #expect(log.isEmpty && log.take() == nil)
    }
}

extension Array {
    /// The only element, or nil when there are none or several.
    var single: Element? { count == 1 ? self[0] : nil }
}
