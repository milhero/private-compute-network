import Foundation
import Testing
@testable import PCNKit

/// A backend whose answers the test sets directly.
actor FakeBackend: Backend {
    var statusResult: Result<LocalStatus, BackendError> = .failure(.agentUnreachable)
    var devicesResult: Result<[Device], BackendError> = .success([])
    var jobsResult: Result<[Job], BackendError> = .success([])
    var pauseResult: Result<Device?, BackendError> = .success(nil)
    var wakeResult: Result<Void, BackendError> = .success(())
    private(set) var listRequests = 0
    private(set) var cancelled: [String] = []
    private(set) var controls: [String] = []
    var cancelResult: Result<Void, BackendError> = .success(())

    func set(status: Result<LocalStatus, BackendError>) { statusResult = status }
    func set(devices: Result<[Device], BackendError>) { devicesResult = devices }
    func set(jobs: Result<[Job], BackendError>) { jobsResult = jobs }
    func set(pause: Result<Device?, BackendError>) { pauseResult = pause }
    func set(wake: Result<Void, BackendError>) { wakeResult = wake }

    func status() async throws -> LocalStatus { try statusResult.get() }
    func devices() async throws -> [Device] { listRequests += 1; return try devicesResult.get() }
    func jobs() async throws -> [Job] { try jobsResult.get() }
    func setPause(device: String, mode: PauseMode) async throws -> Device? { try pauseResult.get() }
    func wake(device: String) async throws { try wakeResult.get() }
    func set(cancel: Result<Void, BackendError>) { cancelResult = cancel }
    func place(job: String, _ placement: Placement) async throws { controls.append("place \(job) \(placement.device ?? "-")") }
    func extend(device: String, until: Date) async throws { controls.append("extend \(device)") }
    func endExtension(device: String) async throws { controls.append("end \(device)") }
    func cancel(job: String) async throws {
        try cancelResult.get()
        cancelled.append(job)
    }
    nonisolated func liveUpdates() -> AsyncThrowingStream<LiveUpdate, any Error> {
        AsyncThrowingStream { $0.finish(throwing: BackendError.agentUnreachable) }
    }
}

@MainActor
@Suite("Network model")
struct NetworkModelTests {
    let launch = Date(timeIntervalSince1970: 1_800_000_000)
    let backend = FakeBackend()

    private func status(hub: Bool = true, paused: PauseMode = .off, running: [Job] = []) -> LocalStatus {
        LocalStatus(device: "macbook-pro", hubReachable: hub, paused: paused, running: running)
    }

    private func model() -> NetworkModel {
        NetworkModel(backend: backend, now: launch)
    }

    @Test func missingConfigIsACalmState() async {
        await backend.set(status: .failure(.notConfigured(.missing)))
        let model = model()
        await model.refresh()
        #expect(model.connection == .notConfigured(.unavailable))
        #expect(model.menuBarState == .agentNotRunning)
    }

    @Test func saysWhatCanBeDoneWithoutAnAgent() async {
        await backend.set(status: .failure(.notConfigured(.missing)))
        let model = NetworkModel(backend: backend, now: launch) { .ready }
        await model.refresh()
        #expect(model.connection == .notConfigured(.ready))
    }

    @Test func agentDown() async {
        let model = model()
        await model.refresh()
        #expect(model.connection == .agentUnreachable)
        #expect(model.menuBarState == .agentNotRunning)
    }

    @Test func hubUnreachableSkipsHubRoutesAndKeepsLastKnownLists() async {
        await backend.set(status: .success(status()))
        await backend.set(devices: .success([Device(name: "vps", online: true)]))
        let model = model()
        await model.refresh()
        #expect(model.devices.count == 1)
        #expect(model.lastHubUpdate != nil)

        await backend.set(status: .success(status(hub: false)))
        await model.refresh()
        #expect(await backend.listRequests == 1)
        #expect(model.menuBarState == .hubUnreachable)
        #expect(model.devices.count == 1)
    }

    @Test func devicesLeaveOutIdentitiesThatRunNoJobs() async {
        // As in `pcn devices`: a command line or Home Assistant has no agent role and runs no jobs.
        await backend.set(status: .success(status()))
        await backend.set(devices: .success([Device(name: "vps", roles: ["agent"]), Device(name: "laptop-cli", roles: ["client"])]))
        let model = model()
        await model.refresh()
        #expect(model.devices.map(\.name) == ["vps"])

        model.apply(Event(kind: .deviceUpdated, device: Device(name: "homeassistant", roles: ["observer"])))
        #expect(model.devices.map(\.name) == ["vps"])
    }

    @Test func forwardedRoutesReportingHubUnreachable() async {
        await backend.set(status: .success(status()))
        await backend.set(devices: .failure(.hubUnreachable))
        let model = model()
        await model.refresh()
        #expect(!model.hubReachable)
        #expect(model.menuBarState == .hubUnreachable)
    }

    @Test func computingPausedAndIdle() async {
        let model = model()
        await backend.set(status: .success(status(running: [Job(id: "j-1", state: .running, device: "macbook-pro")])))
        await model.refresh()
        #expect(model.menuBarState == .computing)
        #expect(model.runningJobs.map(\.id) == ["j-1"])

        await backend.set(status: .success(status(paused: .now)))
        await backend.set(jobs: .success([Job(id: "j-1", state: .succeeded, device: "macbook-pro")]))
        await model.refresh()
        #expect(model.menuBarState == .paused)
        #expect(model.runningJobs.isEmpty)
    }

    @Test func notifiesOnceWhenAJobFinishes() async {
        var finished: [String] = []
        let model = model()
        model.onJobFinished = { finished.append($0.id) }
        await backend.set(status: .success(status()))
        await backend.set(jobs: .success([
            Job(id: "old", state: .failed, finished: launch - 3600),
            Job(id: "a", state: .running),
        ]))
        await model.refresh()
        #expect(finished.isEmpty)

        await backend.set(jobs: .success([
            Job(id: "old", state: .failed, finished: launch - 3600),
            Job(id: "a", state: .failed, finished: launch + 30),
        ]))
        await model.refresh()
        await model.refresh()
        #expect(finished == ["a"])
    }

    @Test func jobEventsKeepTheLastEstimates() async {
        let model = model()
        await backend.set(status: .success(status()))
        await backend.set(jobs: .success([
            Job(id: "a", state: .queued, waiting: "busy",
                estimates: [DeviceEstimate(device: "pc", eligible: true, finish: 600)]),
        ]))
        await model.refresh()
        // Events carry the job without the hub's outlook; the next list brings a fresh one.
        model.apply(Event(kind: .jobUpdated, at: launch, job: Job(id: "a", state: .queued)))
        #expect(model.jobs.first?.waiting == "busy")
        model.apply(Event(kind: .jobUpdated, at: launch, job: Job(id: "a", state: .running, device: "pc")))
        #expect(model.jobs.first?.estimates.map(\.device) == ["pc"])
        #expect(model.jobs.first?.waiting == nil)
        model.apply(Event(kind: .jobUpdated, at: launch, job: Job(id: "a", state: .succeeded, device: "pc")))
        #expect(model.jobs.first?.estimates.isEmpty == true)
    }

    @Test func jobEventsKeepTheExpectedEndOfTheSameRun() async {
        let model = model()
        await backend.set(status: .success(status()))
        var listed = Job(id: "a", state: .running, device: "pc", started: launch, estimates: [DeviceEstimate(device: "pc", eligible: true)])
        listed.ends = launch + 600
        listed.endsLate = launch + 900
        listed.needs = Job.Needs(cpus: 1.5, asksCPUs: 4)
        await backend.set(jobs: .success([listed]))
        await model.refresh()
        model.apply(Event(kind: .jobUpdated, at: launch, job: Job(id: "a", state: .running, device: "pc", started: launch)))
        #expect(model.jobs.first?.ends == launch + 600 && model.jobs.first?.endsLate == launch + 900)
        // Another try starts anew; what the job needs stays the same.
        model.apply(Event(kind: .jobUpdated, at: launch, job: Job(id: "a", state: .running, device: "pc", started: launch + 60)))
        #expect(model.jobs.first?.ends == nil && model.jobs.first?.endsLate == nil)
        #expect(model.jobs.first?.needs == listed.needs)
    }

    @Test func aWaitingJobKeepsTheDeviceItWaitsFor() async {
        let model = model()
        await backend.set(status: .success(status()))
        var listed = Job(id: "a", state: .queued, waiting: "busy", estimates: [DeviceEstimate(device: "pc", eligible: true)])
        listed.waitingDevice = "pc"
        await backend.set(jobs: .success([listed]))
        await model.refresh()
        model.apply(Event(kind: .jobUpdated, at: launch, job: Job(id: "a", state: .queued)))
        #expect(model.jobs.first?.waitingDevice == "pc")
    }

    @Test func queueIsOrderedOldestFirst() async {
        await backend.set(status: .success(status()))
        await backend.set(jobs: .success([
            Job(id: "new", state: .queued, created: launch + 20),
            Job(id: "old", state: .queued, created: launch + 10),
        ]))
        let model = model()
        await model.refresh()
        #expect(model.queuedJobs.map(\.id) == ["old", "new"])
    }

    @Test func aJobPutFirstLeadsTheQueue() async {
        await backend.set(status: .success(status()))
        await backend.set(jobs: .success([
            Job(id: "old", state: .queued, created: launch + 10),
            Job(id: "new", state: .queued, created: launch + 20, placement: Placement(first: true)),
        ]))
        let model = model()
        await model.refresh()
        #expect(model.queuedJobs.map(\.id) == ["new", "old"])
    }

    @Test func placingAndExtendingReloadTheLists() async throws {
        await backend.set(status: .success(status()))
        let model = model()
        await model.refresh()
        try await model.place(job: "j-1", Placement(device: "vps"))
        try await model.extend(device: "vps", until: launch + 3600)
        try await model.extend(device: "vps", until: nil)
        #expect(await backend.controls == ["place j-1 vps", "extend vps", "end vps"])
        #expect(await backend.listRequests == 4)
    }

    @Test func thisMacIsListedFirst() async {
        await backend.set(status: .success(status()))
        await backend.set(devices: .success([Device(name: "vps"), Device(name: "desktop-pc"), Device(name: "macbook-pro")]))
        let model = model()
        await model.refresh()
        #expect(model.sortedDevices.map(\.name) == ["macbook-pro", "desktop-pc", "vps"])
    }

    @Test func wakeTargetOffersOnlyWakeableDevicesButThisMac() async {
        await backend.set(status: .success(status()))
        await backend.set(devices: .success([
            Device(name: "vps", tags: ["vps"]), Device(name: "macbook-pro", wakeable: true),
            Device(name: "desktop-pc", wakeable: true), Device(name: "nas", wakeable: true), Device(name: "laptop"),
        ]))
        let model = model()
        await model.refresh()
        #expect(model.wakeTarget(preferred: nil)?.name == "desktop-pc")
        #expect(model.wakeTarget(preferred: "nas")?.name == "nas")
        #expect(model.wakeTarget(preferred: "gone")?.name == "desktop-pc")
        #expect(model.wakeTarget(preferred: "laptop")?.name == "desktop-pc")
    }

    @Test func missingWakeRouteMarksWakeUnavailable() async {
        await backend.set(status: .success(status()))
        await backend.set(wake: .failure(.unavailable))
        let model = model()
        await model.refresh()
        await model.wake("desktop-pc")
        #expect(model.wakeUnavailable)
        #expect(model.wakeRequest == .idle)
    }

    @Test func failedWakeIsReported() async {
        await backend.set(status: .success(status()))
        await backend.set(wake: .failure(.hubUnreachable))
        let model = model()
        await model.refresh()
        await model.wake("desktop-pc")
        #expect(!model.wakeUnavailable)
        #expect(model.wakeRequest == .failed)
    }

    @Test func refusedPauseIsReverted() async {
        await backend.set(status: .success(status()))
        await backend.set(pause: .failure(.server(status: 500, code: "internal")))
        let model = model()
        await model.refresh()
        await model.setPause(.now)
        #expect(model.thisMac?.paused == .off)
        #expect(model.pauseRequest == .failed)
    }

    @Test func acceptedPauseIsShown() async {
        await backend.set(status: .success(status()))
        await backend.set(pause: .success(Device(name: "macbook-pro", online: true, paused: .afterJob)))
        let model = model()
        await model.refresh()
        await model.setPause(.afterJob)
        #expect(model.thisMac?.paused == .afterJob)
        #expect(model.thisMacDevice?.paused == .afterJob)
        #expect(model.menuBarState == .paused)
    }

    @Test func anotherDeviceIsPausedFromTheWindow() async throws {
        await backend.set(status: .success(status()))
        await backend.set(devices: .success([Device(name: "macbook-pro", online: true), Device(name: "desktop-pc", online: true)]))
        await backend.set(pause: .success(Device(name: "desktop-pc", online: true, paused: .now)))
        let model = model()
        await model.refresh()
        try await model.pause(device: "desktop-pc", mode: .now)
        #expect(model.devices.first { $0.name == "desktop-pc" }?.paused == .now)
        // This Mac is untouched.
        #expect(model.thisMac?.paused == .off)
    }

    @Test func pausingThisMacFromTheWindowShowsInTheMenu() async throws {
        await backend.set(status: .success(status()))
        await backend.set(pause: .success(nil))
        let model = model()
        await model.refresh()
        try await model.pause(device: "macbook-pro", mode: .afterJob)
        #expect(model.thisMac?.paused == .afterJob)
    }

    @Test func aRefusedDevicePauseChangesNothing() async {
        await backend.set(status: .success(status()))
        await backend.set(devices: .success([Device(name: "desktop-pc", online: true)]))
        await backend.set(pause: .failure(.server(status: 403, code: "forbidden")))
        let model = model()
        await model.refresh()
        await #expect(throws: BackendError.self) { try await model.pause(device: "desktop-pc", mode: .now) }
        #expect(model.devices.first?.paused == .off)
    }

    @Test func aCancelledJobIsAskedForAndTheListsReload() async throws {
        await backend.set(status: .success(status()))
        let model = model()
        await model.refresh()
        try await model.cancel(job: "j-1")
        #expect(await backend.cancelled == ["j-1"])
        #expect(await backend.listRequests == 2)
    }

    @Test func aRefusedCancelIsThrown() async {
        await backend.set(status: .success(status()))
        await backend.set(cancel: .failure(.server(status: 409, code: "conflict")))
        let model = model()
        await model.refresh()
        await #expect(throws: BackendError.self) { try await model.cancel(job: "j-1") }
    }
}
