import Foundation
import Testing
@testable import PCNKit

@Suite("The overview")
struct OverviewTests {
    private let devices = [Make.device("pc", color: "purple"), Make.device("vps", color: "blue")]

    private func previous(_ jobs: Int) -> Stats {
        Stats(totals: [StatsRow(key: "pc", jobs: jobs, succeeded: jobs)])
    }

    private func fixture() throws -> Stats {
        try JSONDecoder.pcn().decode(Stats.self, from: try SharedFixture.data("stats.json"))
    }

    @Test func figuresComeFromTheTotals() throws {
        let o = Overview.build(current: try fixture(), previous: previous(4), jobs: [], devices: devices, now: Make.now)
        #expect(o.jobs.count == 7 && o.jobs.delta == 3)
        #expect(o.compute.total == 6873)
        #expect(o.compute.perDevice.map(\.device) == ["pc", "vps"])
        #expect(o.compute.perDevice.map(\.color) == ["purple", "blue"])
        #expect(o.success.succeeded == 6 && o.success.counted == 7 && o.success.failed == 1)
        #expect(o.saved?.time == 5100.0)
    }

    @Test func savedIsHiddenWithoutBaseline() {
        let o = Overview.build(current: .empty, previous: .empty, jobs: [], devices: devices, now: Make.now)
        #expect(o.saved == nil)
        #expect(o.jobs.count == 0 && o.jobs.delta == 0)
        #expect(o.success.succeeded == 0 && o.success.counted == 0 && o.success.failed == 0)
        #expect(o.running.isEmpty && o.next.isEmpty && o.recent.isEmpty && o.chart.bars.isEmpty)
    }

    @Test func savedIsHiddenWhenNothingWasSaved() {
        let none = Stats(saved: SavedTime(baselineTag: "vps", jobs: 4, time: 0))
        #expect(Overview.build(current: none, previous: .empty, jobs: [], devices: devices, now: Make.now).saved == nil)
        let slower = Stats(saved: SavedTime(baselineTag: "vps", jobs: 4, time: -180))
        #expect(Overview.build(current: slower, previous: .empty, jobs: [], devices: devices, now: Make.now).saved == nil)
    }

    @Test func chartStacksComputeByDevice() throws {
        let o = Overview.build(current: try fixture(), previous: .empty, jobs: [], devices: devices,
                               now: Make.at("2026-12-16T12:00:00+01:00"))
        #expect(o.chart.bars.count == 3)
        #expect(o.chart.bars[0].segments.map(\.device) == ["pc", "vps"])
        let times: [TimeInterval] = o.chart.bars[0].segments.map(\.time)
        #expect(times == [2400, 750])
        #expect(o.chart.bars[1].segments.isEmpty)
        #expect(o.chart.bars.map(\.isCurrent) == [false, false, true])
        #expect(o.chart.max == 3723)
        #expect(o.chart.bucket == .day)
    }

    @Test func runningJobShowsProgressFromTheForecast() throws {
        let job = Make.job("r1", .running, device: "pc", started: -10, forecast: 16 * 60)
        let r = try #require(Overview.build(current: .empty, previous: .empty, jobs: [job], devices: devices, now: Make.now).running.single)
        #expect(abs((r.progress ?? 0) - 0.625) < 0.001)
        // Dates carry tiny rounding errors; a millisecond is far below what the page shows.
        #expect(abs((r.remaining ?? 0) - 360) < 0.001)
        #expect(!r.overrun)
        #expect(r.color == "purple")
    }

    @Test func aLongJobStopsAtFullAndSaysSo() throws {
        let job = Make.job("r1", .running, device: "pc", started: -20, forecast: 16 * 60)
        let r = try #require(Overview.build(current: .empty, previous: .empty, jobs: [job], devices: devices, now: Make.now).running.single)
        #expect(r.progress == 1)
        #expect(r.overrun)
        #expect(r.remaining == nil)
    }

    @Test func withoutForecastThereIsNoProgress() throws {
        let job = Make.job("r1", .running, device: "pc", started: -20)
        let r = try #require(Overview.build(current: .empty, previous: .empty, jobs: [job], devices: devices, now: Make.now).running.single)
        #expect(r.progress == nil)
        #expect(!r.overrun)
    }

    @Test func fiftyWaitingJobsShowTheNextTwo() {
        let queued: [Job] = (0..<50).reversed().map { (i: Int) -> Job in
            Make.job("q\(i)", .queued, created: Double(i - 100), waiting: Reason(code: "busy"))
        }
        let o = Overview.build(current: .empty, previous: .empty, jobs: queued, devices: devices, now: Make.now)
        #expect(o.next.map(\.id) == ["q0", "q1"])
        #expect(o.waiting == 50)
        #expect(o.running.isEmpty)
    }

    @Test func recentAreTheLastFourFinished() {
        var jobs: [Job] = (1...6).map { (i: Int) -> Job in
            let state: JobState = i == 3 ? .failed : .succeeded
            return Make.job("f\(i)", state, device: "pc", started: Double(i * 10 - 100), finished: Double(i * 10 - 95))
        }
        jobs.append(Make.job("run", .running, device: "pc", started: -1))
        let o = Overview.build(current: .empty, previous: .empty, jobs: jobs, devices: devices, now: Make.now)
        #expect(o.recent.map(\.id) == ["f6", "f5", "f4", "f3"])
    }
}
