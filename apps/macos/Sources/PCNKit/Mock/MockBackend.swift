import Foundation

/// Situations the mock can simulate, chosen with `--mock-scenario=<name>`
/// or `PCN_MOCK_SCENARIO`, to check how the app looks in each of them.
public enum MockScenario: String, Sendable, CaseIterable {
    /// A busy, healthy network.
    case normal
    /// This Mac runs on battery and takes no work.
    case battery
    /// This Mac is paused.
    case paused
    /// The agent runs, but the hub cannot be reached.
    case hubDown = "hub-down"
    /// Nothing answers on the local API.
    case agentDown = "agent-down"
    /// There is no local-api.json.
    case notConfigured = "not-configured"
    /// The agent does not offer the wake route yet.
    case wakeUnavailable = "wake-unavailable"
    /// Five devices, one never set up, fifty waiting jobs and very long names.
    case busy
    /// Only this Mac, and no jobs at all.
    case empty

    /// Reads `--mock` / `PCN_MOCK=1` and the optional scenario. Returns nil when the mock is off.
    public static func from(arguments: [String], environment: [String: String]) -> MockScenario? {
        let enabled = arguments.contains("--mock") || environment["PCN_MOCK"] == "1"
            || arguments.contains { $0.hasPrefix("--mock-scenario=") }
        guard enabled else { return nil }
        let name = arguments.first { $0.hasPrefix("--mock-scenario=") }
            .map { String($0.dropFirst("--mock-scenario=".count)) }
            ?? environment["PCN_MOCK_SCENARIO"]
        return name.flatMap(MockScenario.init(rawValue:)) ?? .normal
    }
}

/// A `Backend` backed by `MockWorld`, which advances once per second and
/// pushes events to every open live stream, just like the real agent.
public actor MockBackend: Backend {
    private let scenario: MockScenario
    private var world: MockWorld
    private var streams: [UUID: AsyncThrowingStream<LiveUpdate, any Error>.Continuation] = [:]
    private var clock: Task<Void, Never>?
    private var invitation: Invitation?
    private var looks = 0

    public init(scenario: MockScenario = .normal) {
        self.scenario = scenario
        world = MockWorld(
            now: .now,
            blockedReason: scenario == .battery ? "on battery" : nil,
            paused: scenario == .paused ? .now : .off,
            layout: scenario == .busy ? .busy : scenario == .empty ? .empty : .normal
        )
    }

    public func status() async throws -> LocalStatus {
        try checkAgent()
        startClock()
        var status = world.thisMacStatus
        status.hubReachable = scenario != .hubDown
        return status
    }

    public func devices() async throws -> [Device] {
        try checkHub()
        return world.listedDevices()
    }

    public func jobs() async throws -> [Job] {
        try checkHub()
        return world.listedJobs().sorted { ($0.created ?? .distantPast) > ($1.created ?? .distantPast) }
    }

    public func setPause(device: String, mode: PauseMode) async throws -> Device? {
        try checkHub()
        broadcast(world.setPause(mode, of: device, now: .now))
        return world.device(device)
    }

    public func wake(device: String) async throws {
        try checkHub()
        if scenario == .wakeUnavailable { throw BackendError.unavailable }
        world.wake(device, now: .now)
    }

    // MARK: - The window

    public func jobs(_ query: JobQuery) async throws -> [Job] {
        try checkHub()
        return world.jobs(matching: query)
    }

    public func stats(from: Date, to: Date, bucket: StatsBucket, timeZone: String, group: StatsGroup) async throws -> Stats {
        try checkHub()
        return world.stats(from: from, to: to, bucket: bucket, zone: TimeZone(identifier: timeZone) ?? .current, group: group)
    }

    public func measurements(device: String, hours: Int, values: [String]) async throws -> DeviceMeasurements {
        try checkHub()
        return world.measurements(of: device, hours: hours, now: .now)
    }

    public func log(job: String, offset: Int64) async throws -> LogChunk {
        try checkHub()
        guard let text = world.logText(of: job, now: .now) else { throw BackendError.server(status: 404, code: "not_found") }
        let bytes = Data(text.utf8)
        let start = Int(min(max(0, offset), Int64(bytes.count)))
        return LogChunk(text: String(decoding: bytes[start...], as: UTF8.self), next: Int64(bytes.count))
    }

    public nonisolated func followLog(job: String, offset: Int64) -> AsyncThrowingStream<String, any Error> {
        AsyncThrowingStream { continuation in
            let task = Task {
                var offset = offset
                do {
                    while !Task.isCancelled {
                        let chunk = try await self.log(job: job, offset: offset)
                        if !chunk.text.isEmpty { continuation.yield(chunk.text) }
                        offset = chunk.next
                        if await self.hasEnded(job) { break }
                        try await Task.sleep(for: .seconds(1))
                    }
                    continuation.finish()
                } catch {
                    continuation.finish(throwing: error)
                }
            }
            continuation.onTermination = { _ in task.cancel() }
        }
    }

    public func cancel(job: String) async throws {
        try checkHub()
        broadcast(world.cancel(job, now: .now))
    }

    public func place(job: String, _ placement: Placement) async throws {
        try checkHub()
        broadcast(try world.place(job, placement, now: .now))
    }

    public func extend(device: String, until: Date) async throws {
        try checkHub()
        broadcast(world.extend(device, until: until, now: .now))
    }

    public func endExtension(device: String) async throws {
        try checkHub()
        broadcast(world.extend(device, until: nil, now: .now))
    }

    public func settings() async throws -> LocalSettings {
        try checkAgent()
        return world.localSettings
    }

    public func putSettings(_ update: LocalSettingsUpdate) async throws -> LocalSettings {
        try checkAgent()
        let (settings, events) = try world.putSettings(update, now: .now)
        broadcast(events)
        return settings
    }

    public func clearCache() async throws -> ByteCount {
        try checkAgent()
        return try world.clearCache()
    }

    public func setAutoWake(device: String, enabled: Bool) async throws {
        try checkHub()
        broadcast(world.setAutoWake(enabled, of: device, now: .now))
    }

    /// A device called "air" answers after a few seconds and shows 123456.
    public func invite(roles: [String]) async throws -> Invitation {
        try checkHub()
        looks = 0
        let made = Invitation(id: UUID().uuidString, code: "U43A-E37M-YF3U-IAM5", triesLeft: 3, expires: Date.now.addingTimeInterval(15 * 60))
        invitation = made
        return made
    }

    public func invitation(id: String) async throws -> Invitation {
        try checkHub()
        guard var current = invitation, current.id == id else { throw BackendError.server(status: 404, code: "not_found") }
        looks += 1
        if looks == 4, current.state == .open {
            (current.state, current.device, current.system) = (.answered, "air", "macOS")
            invitation = current
        }
        return current
    }

    public func confirm(invitation id: String, number: String) async throws -> Invitation {
        try checkHub()
        guard var current = invitation, current.id == id else { throw BackendError.server(status: 404, code: "not_found") }
        let right = number == "123456"
        if !right { current.triesLeft -= 1 }
        if right || current.triesLeft == 0 { current.state = right ? .confirmed : .refused }
        invitation = current
        if !right { throw BackendError.server(status: 409, code: "wrong_number") }
        return current
    }

    public func withdraw(invitation id: String) async throws {
        try checkHub()
        invitation = nil
    }

    public func remove(device: String) async throws {
        try checkHub()
        world.devices.removeAll { $0.name == device }
    }

    public func sendPresence(_ report: PresenceReport) async throws {
        try checkAgent()
    }

    private func hasEnded(_ job: String) -> Bool {
        world.jobs.first { $0.id == job }?.state.isTerminal ?? true
    }

    public nonisolated func liveUpdates() -> AsyncThrowingStream<LiveUpdate, any Error> {
        let (stream, continuation) = AsyncThrowingStream<LiveUpdate, any Error>.makeStream()
        let id = UUID()
        Task { await self.open(id: id, continuation: continuation) }
        continuation.onTermination = { _ in Task { await self.close(id: id) } }
        return stream
    }

    // MARK: - Internals

    private func open(id: UUID, continuation: AsyncThrowingStream<LiveUpdate, any Error>.Continuation) {
        do {
            try checkHub()
        } catch {
            continuation.finish(throwing: error)
            return
        }
        startClock()
        streams[id] = continuation
        continuation.yield(.opened)
    }

    private func close(id: UUID) {
        streams[id] = nil
    }

    private func checkAgent() throws {
        switch scenario {
        case .notConfigured: throw BackendError.notConfigured(.missing)
        case .agentDown: throw BackendError.agentUnreachable
        default: break
        }
    }

    private func checkHub() throws {
        try checkAgent()
        if scenario == .hubDown { throw BackendError.hubUnreachable }
    }

    private func startClock() {
        guard clock == nil else { return }
        clock = Task { [weak self] in
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(1))
                await self?.tick()
            }
        }
    }

    private func tick() {
        broadcast(world.advance(to: .now))
    }

    private func broadcast(_ events: [Event]) {
        // The hub only streams when it is reachable.
        guard scenario != .hubDown else { return }
        for event in events {
            for continuation in streams.values { continuation.yield(.event(event)) }
        }
    }
}
