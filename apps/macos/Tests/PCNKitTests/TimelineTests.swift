import Foundation
import Testing
@testable import PCNKit

@Suite("The day's timeline")
struct TimelineTests {
    private let day = Make.at("2026-12-18T00:00:00+01:00")
    private var nextDay: Date { day.addingTimeInterval(86400) }

    private func hours(_ h: Double) -> Date { day.addingTimeInterval(h * 3600) }

    @Test func windowCoversTheDaysActivityToTheNextHour() throws {
        let jobs = [
            Make.job("a", .succeeded, device: "pc", started: -314, finished: -284),
            Make.job("b", .failed, device: "vps", started: -60, finished: -55),
            Make.job("c", .running, device: "pc", started: -6, forecast: 16 * 60),
        ]
        let t = Timeline.build(jobs: jobs, devices: [Make.device("pc"), Make.device("vps")],
                               dayStart: day, dayEnd: nextDay, now: Make.now, zone: Make.berlin)
        #expect(t.start == hours(14))
        #expect(t.end == hours(20))
        #expect(t.ticks == (14...20).map { hours(Double($0)) })
        #expect(t.now == Make.now)
        #expect(t.rows.map(\.device) == ["pc", "vps"])
        let running = try #require(t.rows[0].bars.first { $0.job.id == "c" })
        #expect(running.start == Make.now.addingTimeInterval(-6 * 60))
        #expect(running.end == Make.now)
        #expect(running.expectedEnd == Make.now.addingTimeInterval(10 * 60))
        #expect(t.rows[1].bars.single?.expectedEnd == nil)
    }

    /// Jobs at the same time lie above each other; one that ran alone has the full height.
    @Test func jobsAtTheSameTimeGetLanes() {
        let jobs = [
            Make.job("a", .succeeded, device: "pc", started: -120, finished: -60),
            Make.job("b", .succeeded, device: "pc", started: -110, finished: -100),
            Make.job("c", .succeeded, device: "pc", started: -90, finished: -50),
            Make.job("d", .succeeded, device: "pc", started: -30, finished: -20),
            Make.job("e", .succeeded, device: "vps", started: -110, finished: -20),
        ]
        let t = Timeline.build(jobs: jobs, devices: [Make.device("pc"), Make.device("vps")], dayStart: day, dayEnd: nextDay,
                               now: Make.now, zone: Make.berlin)
        #expect(t.rows[0].bars.map { "\($0.id) \($0.lane)/\($0.lanes)" } == ["a 0/2", "b 1/2", "c 1/2", "d 0/1"])
        #expect(t.rows[1].bars.single?.lanes == 1)
    }

    @Test func aFourthJobSharesTheLastLane() {
        let jobs = (0..<5).map { Make.job("j\($0)", .succeeded, device: "pc", started: Double(-60 + $0), finished: -10) }
        let t = Timeline.build(jobs: jobs, devices: [], dayStart: day, dayEnd: nextDay, now: Make.now, zone: Make.berlin)
        #expect(t.rows.single?.bars.map(\.lane) == [0, 1, 2, 2, 2])
        #expect(t.rows.single?.bars.allSatisfy { $0.lanes == Timeline.mostLanes } == true)
    }

    @Test func aQuietDayShowsTheLastSixHours() {
        let t = Timeline.build(jobs: [], devices: [Make.device("pc")], dayStart: day, dayEnd: nextDay, now: Make.now, zone: Make.berlin)
        #expect(t.start == hours(14) && t.end == hours(20))
        #expect(t.rows.single?.bars.isEmpty == true)
    }

    @Test func earlyInTheDayTheWindowStartsAtMidnight() {
        let t = Timeline.build(jobs: [], devices: [Make.device("pc")], dayStart: day, dayEnd: nextDay,
                               now: hours(3 + 10.0 / 60), zone: Make.berlin)
        #expect(t.start == day && t.end == hours(6))
    }

    @Test func aPastDayHasNoNowLine() throws {
        let yesterday = day.addingTimeInterval(-86400)
        let job = Make.job("y", .succeeded, device: "pc", started: -20 * 60, finished: -20 * 60 + 30)
        let t = Timeline.build(jobs: [job], devices: [Make.device("pc")], dayStart: yesterday, dayEnd: day, now: Make.now, zone: Make.berlin)
        #expect(t.now == nil)
        #expect(t.start <= job.started! && t.end >= job.finished!)
        #expect(t.end <= day)
    }

    @Test func devicesThatWereNeverOnlineHaveNoRow() {
        let t = Timeline.build(jobs: [], devices: [Make.device("pc"), Make.device("mac", online: false, seen: false)],
                               dayStart: day, dayEnd: nextDay, now: Make.now, zone: Make.berlin)
        #expect(t.rows.map(\.device) == ["pc"])
    }

    @Test(arguments: [
        ("Europe/Berlin", "2026-10-25T00:30:00+02:00"),
        ("Europe/Berlin", "2026-10-25T02:30:00+01:00"),
        ("Europe/Berlin", "2026-10-25T05:00:00+01:00"),
        ("America/New_York", "2026-11-01T00:30:00-04:00"),
        ("Europe/Berlin", "2026-03-29T04:00:00+02:00"),
    ])
    func theNightsTheClocksChangeShowEveryHourOnce(zoneID: String, at: String) {
        let zone = TimeZone(identifier: zoneID)!
        let now = Make.at(at)
        let range = Zones.day(now, zone: zone)
        let t = Timeline.build(jobs: [], devices: [Make.device("pc")], dayStart: range.start, dayEnd: range.end, now: now, zone: zone)
        #expect((3...8).contains(t.ticks.count))
        #expect(t.ticks.allSatisfy { $0 >= t.start && $0 <= t.end })
        #expect(zip(t.ticks, t.ticks.dropFirst()).allSatisfy { $1.timeIntervalSince($0) == 3600 })
    }
}
