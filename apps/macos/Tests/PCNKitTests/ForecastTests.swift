import Foundation
import Testing
@testable import PCNKit

private func factor(_ code: String, _ minutes: Double, _ args: [String: String] = [:]) -> RunFactor {
    RunFactor(code: code, args: args, extra: minutes * 60)
}

/// 12 minutes instead of the usual 8.
private func slowed(_ device: String) -> DeviceEstimate {
    DeviceEstimate(device: device, eligible: true, finish: 12 * 60, run: 12 * 60, usual: 8 * 60, factors: [
        factor("other_programs", 4.2, ["percent": "60"]), factor("condition", -0.2, ["sensor": "cpu_temp"]),
    ])
}

private func running(_ estimate: DeviceEstimate) -> Job {
    var job = Make.job("r", .running, device: "pc", started: -10, forecast: 8 * 60)
    job.estimates = [estimate]
    job.ends = Make.now + 6 * 60
    job.endsLate = Make.now + 20 * 60
    return job
}

@Suite("What the hub expects of a run")
struct ForecastTests {
    private let de = try! Catalog.texts("de")
    private let en = try! Catalog.texts("en")

    @Test func readsWhatTheHubSays() throws {
        let json = """
            {"id":"j-1","state":"running","device":"pc","started":"2026-12-24T10:00:00Z","waiting_device":"pc",
             "ends":"2026-12-24T10:12:00Z","ends_late":"2026-12-24T10:20:00Z",
             "uses":{"cpus":1.7,"memory":2684354560,"asks_cpus":4,"asks_memory":8589934592},
             "estimates":[{"device":"pc","eligible":true,"run":"12m0s","usual":"8m0s","cpus":2,"memory":4294967296,
               "factors":[{"code":"other_programs","args":{"percent":"60"},"extra":"4m0s"},{"code":"condition","extra":"-30s"},{"extra":"1s"}]}]}
            """
        let job = try JSONDecoder.pcn().decode(Job.self, from: Data(json.utf8))
        #expect(job.waitingDevice == "pc")
        #expect(job.ends == Make.at("2026-12-24T10:12:00Z") && job.endsLate == Make.at("2026-12-24T10:20:00Z"))
        #expect(job.needs == Job.Needs(cpus: 1.7, memory: ByteCount(5 << 29), asksCPUs: 4, asksMemory: ByteCount(8 << 30)))
        let own = try #require(job.ownEstimate)
        #expect(own.usual == 480 && own.cpus == 2 && own.memory == ByteCount(4 << 30))
        #expect(own.factors == [factor("other_programs", 4, ["percent": "60"]), factor("condition", -0.5)])
        let device = try JSONDecoder.pcn().decode(Device.self, from: Data(#"{"name":"pc","busy_until":"2026-12-24T10:12:00Z"}"#.utf8))
        #expect(device.busyUntil == job.ends)
    }

    @Test func anOlderHubSaysNothingOfIt() throws {
        let json = #"{"id":"j-1","state":"running","device":"pc","estimates":[{"device":"pc","eligible":true,"run":"12m0s"}]}"#
        let job = try JSONDecoder.pcn().decode(Job.self, from: Data(json.utf8))
        #expect(job.waitingDevice == nil && job.ends == nil && job.endsLate == nil && job.needs == nil)
        #expect(job.ownEstimate == DeviceEstimate(device: "pc", eligible: true, run: 720))
        #expect(de.runNote(job.ownEstimate) == nil)
        let plain = Make.job("r", .running, device: "pc", started: -10, forecast: 16 * 60)
        #expect(de.doneBy(Now.progress(plain, now: Make.now), now: Make.now) == "fertig gegen 19:30")
        #expect(de.runningNote(plain, now: Make.now) == "10:00 · noch etwa 6 Min.")
    }

    @Test func aRunningJobGoesByWhatTheHubExpectsNow() {
        var job = running(slowed("pc"))
        let now = Now.progress(job, now: Make.now)
        // Longer than the first forecast, yet no guess.
        #expect(now.progress == 0.625 && now.remaining == 360 && !now.overrun)
        #expect(de.doneBy(now, now: Make.now) == "fertig gegen 19:30 (+4 Min.)")
        #expect(de.doneBy(now, now: Make.now, withDelay: false) == "fertig gegen 19:30")
        #expect(de.runningNote(job, now: Make.now)
            == "10:00 · noch etwa 6 Min.\nSpätestens gegen 19:44\nÜblich 8 Min., +4 Min. durch andere Programme (60 %)")
        #expect(en.runningNote(job, now: Make.now)
            == "10:00 · about 6 min left\nBy \(en.timeOfDay(Make.now + 1200)) at the latest\nUsually 8 min, +4 min from other programs (60 %)")
        job.ends = Make.now - 60
        let over = Now.progress(job, now: Make.now)
        #expect(over.progress == 1 && over.overrun && over.remaining == nil)
    }

    @Test func theTimelineEndsWhereTheHubExpectsIt() {
        let day = Zones.day(Make.now, zone: Make.berlin)
        let timeline = Timeline.build(jobs: [running(slowed("pc"))], devices: [Make.device("pc")], dayStart: day.start, dayEnd: day.end,
                                      now: Make.now, zone: Make.berlin)
        #expect(timeline.rows[0].bars.single?.expectedEnd == Make.now + 360)
    }

    @Test func whatIsUsualNeedsNoWords() {
        var calm = slowed("pc")
        calm.run = 8.4 * 60
        func note(_ factors: RunFactor...) -> String? {
            calm.factors = factors
            return de.runNote(calm)
        }
        #expect(note(factor("jobs_beside", 0.2, ["jobs": "1"])) == "üblich 8 Min.")
        #expect(de.doneBy(Now.progress(running(calm), now: Make.now), now: Make.now) == "fertig gegen 19:30")
        #expect(note(factor("jobs_beside", 2, ["jobs": "1"])) == "üblich 8 Min., +2 Min. durch einen weiteren Job daneben")
        #expect(note(factor("jobs_beside", -2, ["jobs": "2"])) == "üblich 8 Min., −2 Min. durch 2 weitere Jobs daneben")
        #expect(note(factor("condition", 2, ["sensor": "cpu_temp"])) == "üblich 8 Min., +2 Min. durch den Zustand des Geräts (\(de.sensorName("cpu_temp")))")
        #expect(note(factor("new_thing", 2)) == "üblich 8 Min., +2 Min. durch new thing")
        calm.basisCode = Reason(code: "no_history")
        #expect(de.runNote(calm) == nil)
        calm.basisCode = nil
        calm.usual = nil
        #expect(de.runNote(calm) == nil)
    }

    @Test func aWaitingJobNamesTheDevice() {
        func why(_ code: String, _ args: [String: String] = [:], on device: String? = "pc", known: Bool = true, in texts: Texts? = nil) -> String {
            var job = Make.job("q", .queued, waiting: Reason(code: code, args: args))
            job.waitingDevice = device
            if known { job.estimates = [DeviceEstimate(device: "pc", eligible: true, busy: true, wait: 11.2 * 60)] }
            return (texts ?? de).queueReason(QueuedJob(job: job, number: 1, finish: nil, stuck: false))
        }
        #expect(why("busy") == "Wartet auf pc, dran in etwa 12 Min.")
        #expect(why("busy", known: false) == "Wartet auf pc")
        #expect(why("busy", in: en) == "Waiting for pc, its turn in about 12 min")
        #expect(why("busy", known: false, in: en) == "Waiting for pc")
        #expect(why("paused") == "pc: Pausiert")
        #expect(why("waking", ["device": "pc"]) == "pc wird geweckt")
        #expect(why("busy", on: nil) == "Alle Geräte ausgelastet")
        #expect(why("no_toolbox", ["toolbox": "video"], on: "mac") == "mac: Keine Umgebung „video“ für den Prozessor")
    }

    @Test func aMissingToolboxStays() {
        var job = Make.job("q", .queued)
        job.estimates = [DeviceEstimate(device: "pc", reasonCode: Reason(code: "no_toolbox", args: ["toolbox": "video"]))]
        #expect(Now.isStuck(job))
        // Too slow is no such reason: with another limit or device it may run.
        job.estimates = [DeviceEstimate(device: "pc", reasonCode: Reason(code: "too_slow"))]
        #expect(!Now.isStuck(job))
    }

    @Test func theChoiceOfADeviceSaysWhatTheJobGetsThere() {
        var job = Make.job("q", .queued)
        job.spec.cpus = 4
        job.spec.memory = ByteCount(6 << 30)
        #expect(de.assignForecast(job, DeviceEstimate(device: "pc", eligible: true, run: 480, usual: 480)) == nil)
        var less = slowed("mac")
        less.memory = ByteCount(4 << 30)
        less.cpus = 2
        #expect(de.assignForecast(job, less) == """
            Üblich 8 Min., +4 Min. durch andere Programme (60 %).
            Bekommt dort 4 GB statt 6 GB Arbeitsspeicher. Bisherige Läufe brauchten weniger.
            Bekommt dort 2 statt 4 Kerne.
            """)
        #expect(de.assignForecast(job, DeviceEstimate(device: "vps", memory: ByteCount(1))) == nil)
        let slow = AssignOption(device: "vps", kind: .blocked,
                                estimate: DeviceEstimate(device: "vps", reasonCode: Reason(code: "too_slow")), later: nil)
        #expect(de.assignHint(slow, best: nil, force: false, NetworkState(), now: Make.now)
            == "Auf vps liefe der Job wahrscheinlich in sein Zeitlimit.")
    }

    @Test func aFullDeviceSaysWhenItHasRoom() {
        var device = Make.device("pc")
        device.running = ["r"]
        let jobs = [running(slowed("pc"))]
        #expect(de.deviceStatusWithRoom(device, jobs: jobs, now: Make.now) == de.deviceStatus(device, jobs: jobs, now: Make.now))
        device.busyUntil = Make.now + 11.5 * 60
        #expect(de.deviceStatusWithRoom(device, jobs: jobs, now: Make.now).hasSuffix(" · Platz für einen weiteren Job in etwa 12 Min."))
    }

    @Test func theDetailsCompareNeedsAndUsualTime() throws {
        var job = Make.job("d", .succeeded, device: "pc", started: -20, finished: -8)
        job.comparison = [slowed("pc")]
        job.needs = Job.Needs(cpus: 1.7, memory: ByteCount(5 << 29), asksCPUs: 4, asksMemory: ByteCount(8 << 30))
        let details = try #require(de.details(job, device: nil))
        #expect(details.needs == "1,7 von 4 Kernen · 2,5 GB von 8 GB")
        #expect(details.comparison.single?.note == "üblich 8 Min., +4 Min. durch andere Programme (60 %)")
        job.needs?.cpus = 0
        #expect(de.details(job, device: nil)?.needs == "2,5 GB von 8 GB")
    }

    @Test func saysWhenNoRunSucceeded() {
        #expect(de.reason(Reason(code: "runs_here", args: ["runs": "5", "passed": "0"]), fallback: nil) == "5 Läufe hier, keiner erfolgreich")
    }
}
