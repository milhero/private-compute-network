import Foundation
import Testing
@testable import PCNKit

@Suite("The statistics")
struct StatisticsTests {
    private let zone = TimeZone(identifier: "Europe/Berlin")!
    private let now = Make.at("2026-12-23T19:00:00+01:00")
    private let devices = [Make.device("mac"), Make.device("pc"), Make.device("vps")]

    private func row(_ key: String, _ jobs: Int, _ compute: TimeInterval, failed: Int = 0) -> StatsRow {
        StatsRow(key: key, jobs: jobs, succeeded: jobs - failed, failed: failed, compute: compute)
    }

    /// Days up to today, oldest first, with the rows of each.
    private func stats(_ days: [[StatsRow]]) -> Stats {
        let today = Zones.instant(year: 2026, month: 12, day: 23, zone: zone)
        var totals: [String: StatsRow] = [:]
        for r in days.joined() {
            let t = totals[r.key] ?? StatsRow(key: r.key)
            totals[r.key] = StatsRow(key: r.key, jobs: t.jobs + r.jobs, succeeded: t.succeeded + r.succeeded,
                                     failed: t.failed + r.failed, compute: t.compute + r.compute)
        }
        return Stats(to: today.addingTimeInterval(86400),
                     buckets: days.enumerated().map {
                         StatsSlice(start: Zones.instant(wall: Zones.wall(today, zone: zone).adding(days: $0 - days.count + 1), zone: zone), rows: $1)
                     },
                     totals: totals.values.sorted { $0.key < $1.key })
    }

    @Test func spansEndWithTodayAndIncludeIt() {
        let week = StatisticsSpan.sevenDays.range(now: now, zone: zone)
        #expect(week.from == Make.at("2026-12-17T00:00:00+01:00"))
        #expect(week.to == Make.at("2026-12-24T00:00:00+01:00"))
        #expect(week.bucket == .day)
        let today = StatisticsSpan.today.range(now: now, zone: zone)
        #expect(today.from == Make.at("2026-12-23T00:00:00+01:00") && today.bucket == .hour)
    }

    /// Three days before the last Monday of March hold a day of 23 hours.
    @Test func spansStartAtMidnightAcrossAClockChange() {
        let span = StatisticsSpan.threeDays.range(now: Make.at("2027-03-29T12:00:00+02:00"), zone: zone)
        #expect(span.from == Make.at("2027-03-27T00:00:00+01:00"))
        #expect(span.to == Make.at("2027-03-30T00:00:00+02:00"))
    }

    @Test func everyDeviceIsListedAlsoAnUnusedOne() throws {
        let s = stats([[row("pc", 4, 3000), row("vps", 1, 600)], [], [row("pc", 2, 2400, failed: 1)]])
        let m = Statistics.build(.threeDays, stats: s, devices: devices, now: now, zone: zone)
        #expect(m.jobs == 7 && m.compute == 6000)
        #expect(m.devices.map(\.name) == ["pc", "vps", "mac"])
        #expect(m.devices.map(\.jobs) == [6, 1, 0])
        #expect(m.devices.map(\.activeDays) == [2, 1, 0])
        #expect(m.devices.map(\.share) == [0.9, 0.1, 0])
        #expect(m.days == 3 && m.activeDays == 2)
        #expect(m.success.succeeded == 6 && m.success.failed == 1)
        #expect(m.busiest?.total == 3600)
        #expect(m.unit == .weekday && m.chart.bars.count == 3 && m.chart.bars[2].isCurrent)
        let de = try Catalog.texts("de")
        #expect(de.usageDetail(m.devices[0], m) == "an 2 von 3 Tagen")
        #expect(de.usageDetail(m.devices[2], m) == "nicht benutzt")
        #expect(de.jobsDetail(m) == "3,5 pro aktivem Tag")
        #expect(de.busiest(m) == "Stärkster Tag: 21.12.2026, 1 Std.")
        #expect(de.statisticsTitle(m) == "Rechenzeit der letzten 3 Tage")
        #expect(StatisticsSpan.allCases.map(de.spanName) == ["Heute", "3 Tage", "7 Tage", "30 Tage", "Gesamt"])
    }

    @Test func aBarKnowsWhichDevicesComputed() throws {
        let stats = try JSONDecoder.pcn().decode(Stats.self, from: try SharedFixture.data("stats.json"))
        let model = Statistics.build(.sevenDays, stats: stats, devices: [], now: Make.now, zone: Make.berlin)
        let bars = model.chart.bars
        #expect(bars.count == 3)
        #expect(bars[0].devices == [DeviceTime(device: "pc", time: 2400), DeviceTime(device: "vps", time: 750)])
        #expect(bars[1].devices.isEmpty)
        #expect(bars.map(\.isCurrent) == [false, false, true])
        #expect(model.chart.max == 3723)
    }

    @Test func aCommandLineIsNoDevice() {
        var cli = Make.device("vps-cli")
        cli.roles = ["submit"]
        let s = stats([[row("pc", 1, 60), row("vps-cli", 1, 0), row("gone", 1, 5)]])
        let m = Statistics.build(.sevenDays, stats: s, devices: devices + [cli], now: now, zone: zone)
        #expect(m.devices.map(\.name) == ["pc", "gone", "mac", "vps"])
    }

    @Test func allBeginsWithTheFirstJob() throws {
        let s = stats(Array(repeating: [], count: 300) + [[row("pc", 1, 60)], [], [row("mac", 1, 30)]])
        let m = Statistics.build(.all, stats: s, devices: devices, now: now, zone: zone)
        #expect(m.days == 3 && m.activeDays == 2 && m.unit == .day)
        #expect(m.since == Make.at("2026-12-21T00:00:00+01:00"))
        #expect(try Catalog.texts("de").statisticsTitle(m) == "Rechenzeit seit 21.12.2026")
    }

    @Test func aLongHistoryIsShownByWeekThenByMonth() {
        let weeks = Statistics.build(.all, stats: stats(Array(repeating: [row("pc", 1, 60)], count: 60)), devices: devices, now: now, zone: zone)
        // 25 October is a Sunday: a week of one day, then eight whole ones and this one up to Wednesday.
        #expect(weeks.unit == .week)
        #expect(weeks.chart.bars.map(\.total) == [60] + Array(repeating: 420, count: 8) + [180])
        #expect(weeks.chart.bars.map(\.isCurrent).last == true)
        let months = Statistics.build(.all, stats: stats(Array(repeating: [row("pc", 1, 60)], count: 400)), devices: devices, now: now, zone: zone)
        #expect(months.unit == .month && months.chart.bars.count == 14)
        #expect(months.chart.bars.last?.total == 1380.0)
        #expect(months.busiest?.total == 60)
    }

    @Test func withoutJobsNothingIsMadeUp() throws {
        for span in StatisticsSpan.allCases {
            let m = Statistics.build(span, stats: .empty, devices: devices, now: now, zone: zone)
            #expect(m.jobs == 0 && m.busiest == nil && m.saved == nil && m.since == nil)
            #expect(m.devices.map(\.name) == ["mac", "pc", "vps"])
            #expect(try Catalog.texts("de").jobsDetail(m) == "noch keine Jobs")
        }
    }

    @Test func answersOfSeveralYearsAreAddedUp() {
        let old = Stats(buckets: [StatsSlice(start: now, rows: [row("pc", 2, 10)])], totals: [row("pc", 2, 10)],
                        saved: SavedTime(baselineTag: "vps", jobs: 1, time: 5))
        let new = Stats(buckets: [StatsSlice(start: now, rows: [row("mac", 1, 4), row("pc", 1, 20, failed: 1)])],
                        totals: [row("mac", 1, 4), row("pc", 1, 20, failed: 1)], saved: SavedTime(baselineTag: "vps", jobs: 2, time: 7))
        let all = Statistics.joined([.empty, old, new])
        #expect(all.buckets.count == 2)
        #expect(all.totals.map(\.key) == ["mac", "pc"])
        #expect(all.totals[1].jobs == 3 && all.totals[1].succeeded == 2 && all.totals[1].failed == 1 && all.totals[1].compute == 30)
        #expect(all.saved == SavedTime(baselineTag: "vps", jobs: 3, time: 12))
    }

    @Test func theBusiestPartOfADeviceCounts() throws {
        let device = try JSONDecoder.pcn().decode(Device.self, from: Data("""
            {"name": "mac", "online": true, "load": {"cpu_percent": 25, "sensors": {"gpu_percent": 100, "load1": 3.5}}}
            """.utf8))
        let de = try Catalog.texts("de")
        #expect(device.load.busiest.percent == 100 && device.load.busiest.isGPU)
        #expect(de.loadLabel(device.load) == "GPU 100 %")
        #expect(de.loadDetail(device.load) == "CPU 25 % · GPU 100 %")
        var load = device.load
        load.cpuPercent = 100
        #expect(de.loadLabel(load) == "CPU 100 %")
        load.gpuPercent = nil
        #expect(de.loadDetail(load) == "CPU 100 %")
    }
}
