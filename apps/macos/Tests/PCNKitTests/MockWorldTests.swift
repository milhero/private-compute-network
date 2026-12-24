import Foundation
import Testing
@testable import PCNKit

@Suite("Mock network")
struct MockWorldTests {
    let start = Date(timeIntervalSince1970: 1_800_000_000)

    @Test func startsBusy() {
        let world = MockWorld(now: start, seed: 1)
        #expect(world.devices.map(\.name) == ["vps", "desktop-pc", "macbook-pro"])
        #expect(world.thisMacStatus.running.count == 1)
        #expect(world.jobs.contains { $0.state == .queued })
    }

    @Test func jobsFlowThroughTheirLifecycleWithinLimits() {
        var world = MockWorld(now: start, seed: 42)
        var finished = 0
        for second in 1...900 {
            for event in world.advance(to: start + TimeInterval(second)) where event.job?.state.isTerminal == true {
                finished += 1
            }
            for device in world.devices {
                #expect(device.running.count <= device.limits.maxJobs)
            }
        }
        #expect(finished > 5)
        #expect(world.jobs.filter { $0.state == .queued }.count <= 5)
    }

    @Test func pauseNowRequeuesThisMacsJob() {
        var world = MockWorld(now: start, seed: 7)
        _ = world.setPause(.now, now: start)
        #expect(world.thisMacStatus.running.isEmpty)
        #expect(world.thisMacStatus.paused == .now)
        _ = world.advance(to: start + 1)
        #expect(world.device(MockWorld.thisMac)?.running.isEmpty == true)
    }

    @Test func anExceptionHoldsAPauseBackUntilItEnds() {
        var world = MockWorld(now: start, seed: 7)
        _ = world.setPause(.afterJob, now: start)
        _ = world.extend(MockWorld.thisMac, until: start + 60, now: start)
        #expect(world.thisMacStatus.paused == .off)
        #expect(world.device(MockWorld.thisMac)?.extended == Extension(until: start + 60, by: MockWorld.thisMac, then: .afterJob))
        _ = world.advance(to: start + 61)
        #expect(world.device(MockWorld.thisMac)?.extended == nil)
        #expect(world.thisMacStatus.paused == .afterJob)
    }

    @Test func pausingAtOnceEndsTheException() {
        var world = MockWorld(now: start, seed: 7)
        _ = world.extend(MockWorld.thisMac, until: start + 60, now: start)
        _ = world.setPause(.afterJob, now: start)
        #expect(world.device(MockWorld.thisMac)?.extended?.then == .afterJob)
        _ = world.setPause(.now, now: start)
        #expect(world.device(MockWorld.thisMac)?.extended == nil)
        #expect(world.thisMacStatus.paused == .now)
    }

    @Test func aForcedJobStartsOnAPausedDevice() throws {
        var world = MockWorld(now: start, seed: 1)
        _ = world.setPause(.now, now: start)
        let job = try #require(world.jobs.last { $0.state == .queued && !$0.spec.gpu })
        _ = try world.place(job.id, Placement(device: MockWorld.thisMac, force: true, first: true), now: start)
        #expect(world.jobs.first { $0.id == job.id }?.placement?.by == MockWorld.thisMac)
        _ = world.advance(to: start + 1)
        #expect(world.jobs.first { $0.id == job.id }?.device == MockWorld.thisMac)
        #expect(throws: BackendError.server(status: 409, code: "conflict")) { try world.place(job.id, .none, now: start) }
    }

    @Test func wakeBringsThePCOnline() {
        var world = MockWorld(now: start, seed: 3)
        #expect(world.device(MockWorld.pc)?.online == false)
        world.wake(MockWorld.pc, now: start)
        _ = world.advance(to: start + 5)
        #expect(world.device(MockWorld.pc)?.online == true)
    }

    @Test func batteryScenarioBlocksThisMac() {
        let world = MockWorld(now: start, seed: 1, blockedReason: "on battery")
        #expect(world.thisMacStatus.blocked == "on battery")
        #expect(world.thisMacStatus.power == .battery)
        #expect(world.thisMacStatus.running.isEmpty)
    }

    @Test func scenarioFromLaunchArguments() {
        #expect(MockScenario.from(arguments: ["app"], environment: [:]) == nil)
        #expect(MockScenario.from(arguments: ["app", "--mock"], environment: [:]) == .normal)
        #expect(MockScenario.from(arguments: ["app"], environment: ["PCN_MOCK": "1"]) == .normal)
        #expect(MockScenario.from(arguments: ["app", "--mock-scenario=hub-down"], environment: [:]) == .hubDown)
        #expect(MockScenario.from(arguments: ["app", "--mock"], environment: ["PCN_MOCK_SCENARIO": "battery"]) == .battery)
        #expect(MockScenario.from(arguments: ["app", "--mock-scenario=unknown"], environment: [:]) == .normal)
    }
}
