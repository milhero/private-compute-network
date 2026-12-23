import Foundation
import Testing
@testable import PCNKit

/// The same cases as in the Windows app's DevicePageTests: both apps have to show the same.
@Suite("The page of a device")
struct DevicePageTests {
    static let berlin = TimeZone(identifier: "Europe/Berlin")!
    let de = try! Catalog.texts("de")
    let decoder = JSONDecoder.pcn()
    let now = RFC3339.parse("2026-12-23T18:34:20Z")!

    func measured() throws -> DeviceMeasurements {
        try decoder.decode(DeviceMeasurements.self, from: try SharedFixture.data("measurements.json"))
    }

    func pc(_ rest: String = "") throws -> Device {
        try decoder.decode(Device.self, from: """
            {"name": "pc", "online": true, "limits": {"max_jobs": 11, "cpus": 11, "memory": 26843545600, "gpu": true},
             "load": {"cpu_percent": 12.5, "cores": 12, "mem_free": 1, "mem_total": 2, "host_mem_free": 8589934592, "host_mem_total": 34359738368,
                      "disk_free": 936302870528, "cache_used": 2468432901, "sensors": {"gpu_percent": 3, "gpu_temp": 48.9, "gpu_watts": 20.85}}\(rest)}
            """.data)
    }

    @Test func readsWhatTheHubMeasured() throws {
        let measured = try measured()
        // A point without a time, a value without samples and one that is no list are left out.
        #expect(measured.points.count == 3)
        #expect(measured.points[0].values["gpu_percent"] == Measure(samples: 6, mean: 90))
        #expect(Array(measured.points[1].values.keys) == ["cpu_percent"])
        #expect(measured.points[2].values["cpu_percent"]?.mean == 30)
        #expect(measured.slowdown == 0.7 && measured.runs == 59 && measured.influences.count == 3)
        #expect(try decoder.decode(DeviceMeasurements.self, from: #"{"device": "vps", "points": null}"#.data).points.isEmpty)
    }

    @Test func anHourHasOneStepPerMinuteAndGapsWhereNothingWasMeasured() throws {
        let curves = DevicePage.curves(try measured(), device: try pc(), span: .hour, now: now, zone: Self.berlin)
        #expect(curves.count == 60)
        #expect(curves.start == RFC3339.parse("2026-12-23T17:35:00Z"))
        #expect(curves.load.map(\.sensor) == ["cpu_percent", "gpu_percent", "memory"])
        #expect(curves.heat.map(\.sensor) == ["gpu_temp"])
        let cpu = curves.load[0].points
        #expect([cpu[25], cpu[26], cpu[27], cpu[28], cpu[56]] == [nil, 20, 60, nil, 30])
        // 8 of 32 GiB are free: three quarters are in use. The memory is that of the PC, not of its WSL part.
        #expect(curves.load[2].points[26] == 75)
        #expect(curves.ticks.map { de.curveTick(.hour, $0) } == ["18:40", "18:50", "19:00", "19:10", "19:20", "19:30"])
        #expect(de.curveTip(curves, curves.load, step: 26) == "19:01: CPU 20 % · GPU 90 % · Speicher 75 %")
        #expect(de.curveTip(curves, curves.heat, step: 26) == "19:01: GPU 50 °C")
        #expect(de.curveTip(curves, curves.load, step: 25) == nil)
    }

    @Test func aDayJoinsTenMinutesByTheirSamples() throws {
        let curves = DevicePage.curves(try measured(), device: try pc(), span: .day, now: now, zone: Self.berlin)
        #expect(curves.count == 144)
        // 6 samples of 20 and 2 of 60.
        #expect(curves.load[0].points[140] == 30)
        #expect(curves.ticks.map { de.curveTick(.day, $0) } == ["21:00", "0:00", "3:00", "6:00", "9:00", "12:00", "15:00", "18:00"])
    }

    @Test func aWeekIsMarkedInTheMiddleOfEachDayAlsoWhenTheClocksChange() throws {
        // The clocks go back in the night to Sunday, 25 October 2026.
        let curves = DevicePage.curves(DeviceMeasurements(), device: try pc(), span: .week,
                                       now: RFC3339.parse("2026-10-27T12:00:00Z")!, zone: Self.berlin)
        #expect(curves.count == 168)
        #expect(curves.load.isEmpty)
        #expect(curves.ticks.map { de.curveTick(.week, $0) } == ["Mi", "Do", "Fr", "Sa", "So", "Mo", "Di"])
        #expect(curves.ticks.allSatisfy { de.timeOfDay($0) == "12:00" })
        #expect(curves.end.timeIntervalSince(curves.start) == 7 * 86_400)
    }

    @Test func figuresTellWhatIsInUseNow() throws {
        let figures = de.deviceFigures(try pc())
        #expect(figures.map(\.title) == ["Prozessor", "Grafikkarte", "Speicher frei", "Festplatte frei"])
        #expect(figures.map(\.value) == ["13 %", "3 %", de.bytes(ByteCount(8 << 30)), de.bytes(ByteCount(936_302_870_528))])
        #expect(figures.map(\.detail) == ["12 Kerne", "49 °C · 21 W", "von " + de.bytes(ByteCount(32 << 30)), de.bytes(ByteCount(2_468_432_901)) + " Cache"])
        // Away, the last values would look like current ones.
        var away = try pc()
        away.online = false
        #expect(de.deviceFigures(away).isEmpty)
        // A server without a graphics card has no figure for one.
        var server = try pc()
        server.load = Device.Load(cpuPercent: 5)
        #expect(!de.deviceFigures(server).contains { $0.title == "Grafikkarte" })
    }

    @Test func limitsNameTheProjectsOfADeviceThatTakesOnlySome() throws {
        let limits = de.deviceLimits(try pc())
        #expect(limits.map(\.title) == ["Kerne", "Speicher", "Grafikkarte", "Gleichzeitig", "Projekte"])
        #expect(limits.map(\.value) == ["11 von 12", de.bytes(ByteCount(25 << 30)), "ja", "11 Jobs", "alle"])
        #expect(de.deviceLimits(try pc(#", "projects": ["web-shop", "image-tools"]"#)).last?.value == "web-shop, image-tools")
    }

    @Test func slowsNamesTheStrongestFirstAndLeavesOutNoise() throws {
        #expect(de.deviceSlows(try pc(), try measured()).map { $0.replacing("\u{a0}", with: " ") } == [
            "Nutzen mehrere Jobs zusammen alle Kerne, dauert jeder etwa 70 % länger.",
            "Grafiktemperatur: Bei 48 °C statt 40 °C dauert ein Job 12 % kürzer.",
            "Ausgelagerter Speicher: Bei \(de.bytes(ByteCount(24_536_678))) statt \(de.bytes(ByteCount(15_309_210))) dauert ein Job 4 % länger.",
        ])
        #expect(de.deviceSlows(try pc(), try measured())[0].contains("70\u{a0}% länger"))
        // One job at a time never has another beside it.
        var single = try pc()
        single.limits.maxJobs = 1
        #expect(de.deviceSlows(single, DeviceMeasurements(slowdown: 0.7, runs: 3)) == ["Noch hat kein Messwert die Dauer klar verändert (3 Läufe bisher)."])
    }

    @Test func anUnknownSensorKeepsItsName() {
        #expect(de.sensorName("fan_speed") == "fan speed")
        #expect(de.sensorValue("load1", 1.5) == "1,5")
        #expect(de.sensorValue("net_in", 0x1p20) == de.bytes(ByteCount(1 << 20)) + "/s")
    }
}
