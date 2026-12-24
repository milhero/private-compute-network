import Foundation
import Testing
@testable import PCNKit

/// A connected network of three devices, seen from "pc".
private func network(_ jobs: [Job] = [], connection: ConnectionState = .connected, hub: Bool = true) -> NetworkState {
    NetworkState(connection: connection, thisMac: LocalStatus(device: "pc", hubReachable: hub),
                 devices: [Make.device("vps"), Make.device("mac"), Make.device("pc")], jobs: jobs, lastHubUpdate: Make.now)
}

private func free(_ device: String, _ finish: Double, wait: Double = 0) -> DeviceEstimate {
    DeviceEstimate(device: device, eligible: true, busy: wait > 0, wait: wait * 60, finish: finish * 60, canForce: wait > 0)
}

private func out(_ device: String, _ code: String, canForce: Bool = false) -> DeviceEstimate {
    DeviceEstimate(device: device, eligible: false, reason: code, reasonCode: Reason(code: code), canForce: canForce)
}

private func queued(_ id: String, created: Double = -1, _ estimates: [DeviceEstimate] = [], waiting: Reason? = nil,
                    placement: Placement? = nil) -> Job {
    var job = Make.job(id, .queued, created: created, waiting: waiting)
    job.estimates = estimates
    job.placement = placement
    return job
}

@Suite("The page Now")
struct NowTests {
    private let de = try! Catalog.texts("de")
    private let en = try! Catalog.texts("en")

    private func build(_ state: NetworkState, earlier: [Job] = [], complete: Bool = true, settled: [String] = []) -> NowModel {
        Now.build(state, earlier: earlier, complete: complete, settled: settled, now: Make.now, zone: Make.berlin)
    }

    @Test func aQuietNetworkIsFine() {
        let state = network()
        let now = build(state)
        #expect(now.situation == .fine && now.running == 0 && now.waiting == 0)
        #expect(de.headline(now, state) == "Alles in Ordnung")
        #expect(de.summary(now, state) == "Gerade rechnet nichts.")
        #expect(now.devices.map(\.device.name) == ["pc", "mac", "vps"])
    }

    @Test func theSummaryCountsWhatRunsWaitsAndIsDone() {
        let state = network([
            Make.job("r1", .running, device: "pc", started: -3), Make.job("r2", .running, device: "mac", started: -2), Make.job("q1", .queued),
        ])
        let earlier = [
            Make.job("d1", .succeeded, device: "pc", started: -60, finished: -50),
            // Started yesterday, done today; and one from yesterday.
            Make.job("d2", .succeeded, device: "pc", started: -20 * 60, finished: -10 * 60),
            Make.job("d3", .succeeded, device: "pc", started: -30 * 60, finished: -25 * 60),
        ]
        let now = build(state, earlier: earlier)
        #expect(de.summary(now, state) == "2 Jobs rechnen, 1 wartet. Heute 2 fertig.")
        #expect(en.summary(now, state) == "2 jobs are computing, 1 is waiting. 2 done today.")
        #expect(de.headline(now, state) == "Alles in Ordnung")
        // Without all of today's jobs the count would be wrong.
        #expect(de.summary(build(state, earlier: earlier, complete: false), state) == "2 Jobs rechnen, 1 wartet.")
        #expect(de.summary(build(network([Make.job("q", .queued)])), network()) == "1 Job wartet.")
    }

    @Test func withoutTheHubThePageSaysSo() {
        let state = network(hub: false)
        let now = build(state)
        #expect(de.headline(now, state) == de.headerTitle(state))
        #expect(de.summary(now, state) == de.headerSubtitle(state))
        #expect(de.noDevices(state) == "Erscheinen wieder, sobald der Hub erreichbar ist.")
        #expect(de.noDevices(state) != de.noDevices(network(connection: .agentUnreachable)))
        #expect(de.noDevices(network()) == de[.noDevices])
    }

    @Test func aFailedJobStaysUntilItIsSettled() {
        var failed = Make.job("f", .failed, device: "pc", started: -30, finished: -20)
        failed.exitCode = 2
        let state = network()
        let now = build(state, earlier: [failed])
        #expect(now.situation == .failed)
        #expect(de.headline(now, state) == "1 Job ist fehlgeschlagen")
        #expect(de.failureDetail(failed, now: Make.now) == "Fehlgeschlagen auf pc · vor 20 Min. · Exit-Code 2")
        failed.exitCode = 137 // stopped by force
        #expect(de.failureDetail(failed, now: Make.now) == "Fehlgeschlagen auf pc · vor 20 Min. · vermutlich zu wenig Speicher")
        #expect(build(state, earlier: [failed], settled: ["f"]).failures.isEmpty)
        #expect(build(state, earlier: [Make.job("old", .failed, device: "pc", started: -26 * 60, finished: -25 * 60)]).failures.isEmpty)
    }

    @Test(arguments: [(JobState.succeeded, 0), (.running, 0), (.queued, 0), (.cancelled, 1), (.failed, 1)])
    func aLaterRunSettlesAFailure(later: JobState, open: Int) {
        let failed = Make.job("f", .failed, device: "pc", started: -30, finished: -20)
        let again = Make.job("again", later, device: "pc", started: -10, finished: later.isTerminal ? -5 : nil)
        #expect(build(network([failed, again])).failures.count == open)
        // Another job of the project says nothing about this one.
        let other = Make.job("other", .succeeded, device: "pc", name: "lint", started: -10, finished: -5)
        #expect(build(network([failed, other])).failures.count == 1)
    }

    @Test func aRunningJobShowsProgressFromTheForecast() throws {
        var job = Make.job("r1", .running, device: "pc", started: -10, forecast: 16 * 60)
        let running = try #require(build(network([job])).devices[0].jobs.single)
        #expect(running.progress == 0.625)
        #expect(running.remaining == 360)
        #expect(de.doneBy(running, now: Make.now) == "fertig gegen 19:30")

        job.forecast = 5 * 60
        let late = Now.progress(job, now: Make.now)
        #expect(late.progress == 1 && late.overrun && late.remaining == nil)
        #expect(de.doneBy(late, now: Make.now) == nil)
        job.forecast = nil
        #expect(Now.progress(job, now: Make.now).progress == nil)
    }

    @Test func theQueueHasTheOrderOfTheHub() {
        let state = network([
            queued("late", created: -5), queued("early", created: -9, [free("pc", 12), free("mac", 5)]),
            queued("first", placement: Placement(first: true)),
        ])
        let queue = build(state).queue
        #expect(queue.map(\.job.id) == ["first", "early", "late"])
        #expect(queue.map(\.number) == [1, 2, 3])
        #expect(queue[1].finish == Make.now + 300)
        #expect(queue[2].finish == nil)
        #expect(de.placementNote(queue[0].job) == "vorgezogen")
        #expect(de.placementNote(queue[1].job) == nil)
    }

    @Test func aJobThatFitsNoDeviceIsStuck() throws {
        let job = queued("q", [out("pc", "no_gpu"), out("mac", "no_gpu")], waiting: Reason(code: "no_gpu"))
        let state = network([job])
        let now = build(state)
        #expect(now.situation == .stuck)
        #expect(de.headline(now, state) == "1 Job kann nirgends laufen")
        #expect(de.queueReason(now.queue[0]) == "Kann nirgends laufen: Keine Grafikkarte")
        let mixed = build(network([queued("q", [out("pc", "no_gpu"), out("mac", "arch")])])).queue[0]
        #expect(de.queueReason(mixed).hasPrefix("Kann nirgends laufen: pc: Keine Grafikkarte, mac: "))

        // A device that is only paused, or could be forced, will take it one day.
        #expect(!Now.isStuck(queued("q", [out("pc", "no_gpu"), out("mac", "paused")])))
        #expect(!Now.isStuck(queued("q", [out("pc", "avoided", canForce: true)])))
        #expect(!Now.isStuck(queued("q")))
        // Bound to one device, only that one counts.
        #expect(Now.isStuck(queued("q", [free("pc", 3), out("mac", "no_gpu")], placement: Placement(device: "mac"))))
    }
}

@Suite("Assigning a job by hand")
struct AssignmentTests {
    private let de = try! Catalog.texts("de")

    private func build(_ estimates: DeviceEstimate...) -> AssignModel {
        let job = queued("q", estimates)
        return Assignment.build(job, network([job]))
    }

    private func detail(_ option: AssignOption) -> String {
        de.assignDetail(option, network(), now: Make.now)
    }

    @Test func eachDeviceTellsWhenItWouldBeDone() {
        let model = build(free("vps", 14), free("pc", 5, wait: 3), out("mac", "no_gpu"))
        #expect(model.options.map(\.device) == ["pc", "mac", "vps"])
        #expect(model.options.map(\.kind) == [.busy, .impossible, .free])
        #expect(model.options.map(detail) == ["frei in 3 Min. · fertig in 5 Min.", "Keine Grafikkarte", "frei · fertig in 14 Min."])
        #expect(de.automaticDetail(model) == "zurzeit pc, fertig in 5 Min.")
        #expect(model.options.map(\.canForce) == [true, false, false])
    }

    @Test func theButtonSaysWhatHappens() {
        var asleep = free("mac", 6)
        asleep.wake = 60
        let model = build(free("pc", 5, wait: 3), asleep, out("vps", "paused", canForce: true))
        let (pc, mac, vps) = (model.options[0], model.options[1], model.options[2])
        #expect(de.assignButton(nil, force: false) == "Automatisch verteilen")
        #expect(de.assignButton(pc, force: false) == "Für pc vormerken")
        #expect(de.assignButton(pc, force: true) == "Trotzdem auf pc starten")
        #expect(de.assignButton(mac, force: false) == "mac wecken und starten")
        #expect(de.assignButton(vps, force: false) == "Für vps vormerken")
        #expect(de.assignButton(vps, force: true) == "Trotzdem auf vps starten")

        func hint(_ option: AssignOption?, _ force: Bool) -> String? {
            de.assignHint(option, best: model.best, force: force, network(), now: Make.now)
        }
        #expect(hint(nil, false) == nil)
        #expect(hint(pc, false) == nil)
        #expect(hint(pc, true) == "pc ist belegt. Die laufenden Jobs dort werden langsamer.")
        #expect(hint(mac, false) == "Etwa 1 Min. später fertig als auf pc.")
        #expect(hint(vps, false) == "vps nimmt gerade keine Jobs an (Pausiert). Der Job wartet so lange.")
        #expect(hint(vps, true) == "vps nimmt gerade keine Jobs an (Pausiert). Dieser startet trotzdem.")
    }

    @Test func aJobBoundElsewhereShowsWhatTheDeviceDoes() {
        let model = build(free("pc", 5), out("mac", "pinned_elsewhere"), out("vps", "pinned_elsewhere"))
        #expect(model.options.map(\.kind) == [.free, .free, .free])
        #expect(detail(model.options[1]) == "Bereit")
    }
}

@Suite("Exceptions")
struct ExtensionTests {
    private let de = try! Catalog.texts("de")

    private func at(_ day: Int, _ hour: Int, _ minute: Int = 0) -> Date {
        Zones.instant(year: 2026, month: 12, day: day, hour: hour, minute: minute, zone: Make.berlin)
    }

    @Test(arguments: [
        (19, 24, "23:00|1:00|Morgen 7:00"), (22, 45, "1:00|Morgen 7:00"), (0, 10, "1:00|7:00|23:00"), (6, 50, "23:00|1:00"),
    ])
    func offersTheTimesAhead(hour: Int, minute: Int, expected: String) {
        let now = at(18, hour, minute)
        let offered = ExtensionTimes.suggested(now: now, zone: Make.berlin)
        #expect(offered.map(de.extensionTimeName).joined(separator: "|") == expected)
        #expect(offered.allSatisfy { (1800...86400).contains($0.until.timeIntervalSince(now)) })
    }

    @Test func aTimeOfDayMeansTheNextOne() {
        #expect(ExtensionTimes.next(hour: 23, minute: 0, now: at(18, 19), zone: Make.berlin) == at(18, 23))
        #expect(ExtensionTimes.next(hour: 1, minute: 0, now: at(18, 19), zone: Make.berlin) == at(19, 1))
    }

    @Test func theExceptionSaysWhoSetItAndWhatComesAfter() {
        var device = Make.device("pc")
        device.extended = Extension(until: at(19, 1), by: "mac", then: .afterJob)
        #expect(de.extensionNote(device, now: Make.now) == "Ausnahme bis 1:00, eingestellt auf mac")
        #expect(de.extensionMark(device, now: Make.now) == "bis 1:00")
        #expect(de.extendEffect(device, now: Make.now)
            == "Bis dahin hält keine Automation pc an. Danach macht pc den laufenden Job fertig und pausiert.")
        #expect(de.extensionNote(device, now: at(19, 1)) == nil)
        var paused = Make.device("pc")
        paused.paused = .now
        #expect(de.extendEffect(paused, now: Make.now).hasSuffix("Danach pausiert pc wieder."))
    }
}
