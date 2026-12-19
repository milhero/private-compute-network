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
        let t = Timeline.build(jobs: jobs, devices: [Make.device("pc", color: "purple"), Make.device("vps", color: "blue")],
                               dayStart: day, dayEnd: nextDay, now: Make.now, zone: Make.berlin)
        #expect(t.start == hours(14))
        #expect(t.end == hours(20))
        #expect(t.ticks == (14...20).map { hours(Double($0)) })
        #expect(t.now == Make.now)
        #expect(t.rows.map(\.device) == ["pc", "vps"])
        #expect(t.rows[0].color == "purple")
        let running = try #require(t.rows[0].bars.first { $0.job.id == "c" })
        #expect(running.start == Make.now.addingTimeInterval(-6 * 60))
        #expect(running.end == Make.now)
        #expect(running.expectedEnd == Make.now.addingTimeInterval(10 * 60))
        #expect(t.rows[1].bars.single?.expectedEnd == nil)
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
        let range = PeriodRange.for(.today, now: now, zone: zone)
        let t = Timeline.build(jobs: [], devices: [Make.device("pc")], dayStart: range.from, dayEnd: range.to, now: now, zone: zone)
        #expect((3...8).contains(t.ticks.count))
        #expect(t.ticks.allSatisfy { $0 >= t.start && $0 <= t.end })
        #expect(zip(t.ticks, t.ticks.dropFirst()).allSatisfy { $1.timeIntervalSince($0) == 3600 })
    }
}
