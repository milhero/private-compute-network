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

    public init(scenario: MockScenario = .normal) {
        self.scenario = scenario
        world = MockWorld(
            now: .now,
            blockedReason: scenario == .battery ? "on battery" : nil,
            paused: scenario == .paused ? .now : .off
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
        return world.devices
    }

    public func jobs() async throws -> [Job] {
        try checkHub()
        return world.listedJobs().sorted { ($0.created ?? .distantPast) > ($1.created ?? .distantPast) }
    }

    public func setPause(device: String, mode: PauseMode) async throws -> Device? {
        try checkHub()
        broadcast(world.setPause(mode, now: .now))
        return world.device(device)
    }

    public func wake(device: String) async throws {
        try checkHub()
        if scenario == .wakeUnavailable { throw BackendError.unavailable }
        world.wake(device, now: .now)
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
