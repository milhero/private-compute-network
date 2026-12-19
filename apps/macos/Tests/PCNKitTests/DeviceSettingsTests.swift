import Foundation
import Testing
@testable import PCNKit

/// An agent that keeps this Mac's settings and refuses what the test tells it to.
actor SettingsBackend: Backend {
    var stored: LocalSettings
    var refusal: BackendError?
    var loadFailure: BackendError?
    var clearFailure: BackendError?
    private(set) var sent: [LocalSettingsUpdate] = []
    private(set) var reads = 0

    init(_ stored: LocalSettings) { self.stored = stored }

    func refuse(with error: BackendError?) { refusal = error }
    func failLoad(with error: BackendError?) { loadFailure = error }
    func failClear(with error: BackendError?) { clearFailure = error }

    func status() async throws -> LocalStatus { throw BackendError.agentUnreachable }
    func devices() async throws -> [Device] { [] }
    func jobs() async throws -> [Job] { [] }
    func setPause(device: String, mode: PauseMode) async throws -> Device? { nil }
    func wake(device: String) async throws {}
    nonisolated func liveUpdates() -> AsyncThrowingStream<LiveUpdate, any Error> {
        AsyncThrowingStream { $0.finish() }
    }

    func settings() async throws -> LocalSettings {
        reads += 1
        if let loadFailure { throw loadFailure }
        return stored
    }

    func putSettings(_ update: LocalSettingsUpdate) async throws -> LocalSettings {
        sent.append(update)
        if let refusal { throw refusal }
        if let cpus = update.cpus { stored.limits.cpus = cpus }
        if let memory = update.memory { stored.limits.memory = memory }
        if let cache = update.cacheLimit { stored.cacheLimit = cache }
        if let mode = update.whileActive { stored.whileActive = mode }
        return stored
    }

    func clearCache() async throws -> ByteCount {
        if let clearFailure { throw clearFailure }
        let freed = stored.hardware.cacheUsed
        stored.hardware.cacheUsed = .zero
        return freed
    }
}

@MainActor
@Suite("Device settings")
struct DeviceSettingsTests {
    private static func mac() -> LocalSettings {
        var s = LocalSettings()
        s.modes = [.full, .gentle, .away]
        s.limits.cpus = 4
        s.limits.memory = ByteCount(8 << 30)
        s.cacheLimit = ByteCount(20 << 30)
        s.hardware.cpus = 10
        s.hardware.memory = ByteCount(24 << 30)
        s.hardware.cacheUsed = ByteCount(3 << 30)
        return s
    }

    @Test func theAgentsSettingsAreLoaded() async {
        let settings = DeviceSettings(backend: SettingsBackend(Self.mac()))
        await settings.load()
        #expect(settings.settings == Self.mac())
        #expect(settings.loadError == nil)
    }

    @Test func aFailedLoadIsShownUntilTheNextOneWorks() async {
        let backend = SettingsBackend(Self.mac())
        await backend.failLoad(with: .agentUnreachable)
        let settings = DeviceSettings(backend: backend)
        await settings.load()
        #expect(settings.settings == nil)
        #expect(settings.loadError as? BackendError == .agentUnreachable)

        await backend.failLoad(with: nil)
        await settings.load()
        #expect(settings.settings == Self.mac())
        #expect(settings.loadError == nil)
    }

    @Test func anAcceptedChangeTakesTheAgentsAnswer() async {
        let settings = DeviceSettings(backend: SettingsBackend(Self.mac()))
        await settings.load()
        let before = settings.revision

        let saved = await settings.send(LocalSettingsUpdate(cpus: 6), field: "limits.cpus")

        #expect(saved)
        #expect(settings.settings?.limits.cpus == 6)
        #expect(settings.problem("limits.cpus") == nil)
        #expect(settings.revision > before)
    }

    @Test func aRefusedChangeKeepsTheStoredValueAndSaysWhyBelowTheField() async {
        let backend = SettingsBackend(Self.mac())
        let settings = DeviceSettings(backend: backend)
        await settings.load()
        let before = settings.revision
        await backend.refuse(with: .refused(fields: ["limits.memory": "must be from 1.0 GiB to 22 GiB"], message: "out of bounds"))

        let saved = await settings.send(LocalSettingsUpdate(memory: ByteCount(23 << 30)), field: "limits.memory")

        #expect(!saved)
        // The control goes back to what the agent keeps: the stored value and a new revision.
        #expect(settings.settings?.limits.memory == ByteCount(8 << 30))
        #expect(settings.revision > before)
        guard case .refused(let fields, _)? = settings.problem("limits.memory") as? BackendError else {
            Issue.record("the refusal is kept for the field")
            return
        }
        #expect(fields["limits.memory"] == "must be from 1.0 GiB to 22 GiB")
        #expect(settings.problem("limits.cpus") == nil)
    }

    @Test func aLaterChangeOfTheFieldClearsItsProblem() async {
        let backend = SettingsBackend(Self.mac())
        let settings = DeviceSettings(backend: backend)
        await settings.load()
        await backend.refuse(with: .refused(fields: ["limits.cpus": "must be from 1 to 10"], message: ""))
        await settings.send(LocalSettingsUpdate(cpus: 12), field: "limits.cpus")
        #expect(settings.problem("limits.cpus") != nil)

        await backend.refuse(with: nil)
        await settings.send(LocalSettingsUpdate(cpus: 8), field: "limits.cpus")
        #expect(settings.problem("limits.cpus") == nil)
        #expect(settings.settings?.limits.cpus == 8)
    }

    @Test func clearingTheCacheSaysWhatWasFreedAndReadsTheSettingsAgain() async {
        let backend = SettingsBackend(Self.mac())
        let settings = DeviceSettings(backend: backend)
        await settings.load()

        let result = await settings.clearCache()

        #expect(result == .freed(ByteCount(3 << 30)))
        #expect(settings.settings?.hardware.cacheUsed == .zero)
        #expect(await backend.reads == 2)
    }

    @Test func clearingTheCacheWhileAJobRunsSaysItIsBusy() async {
        let backend = SettingsBackend(Self.mac())
        await backend.failClear(with: .busy)
        let settings = DeviceSettings(backend: backend)
        await settings.load()

        #expect(await settings.clearCache() == .busy)
        #expect(settings.settings?.hardware.cacheUsed == ByteCount(3 << 30))
    }
}
