import Foundation

/// Where the app gets its data from: the local agent, or the mock network.
/// Methods throw `BackendError` (or `CancellationError` when the task was cancelled).
public protocol Backend: Sendable {
    func status() async throws -> LocalStatus
    func devices() async throws -> [Device]
    func jobs() async throws -> [Job]

    /// Opens the live stream. The stream first yields `.opened` once the
    /// connection stands, then events, and ends or throws when it drops.
    func liveUpdates() -> AsyncThrowingStream<LiveUpdate, any Error>

    /// Pauses or resumes a device. Returns the updated device when the hub sent it back.
    func setPause(device: String, mode: PauseMode) async throws -> Device?

    /// Asks the hub to wake a sleeping device (wake-on-LAN).
    func wake(device: String) async throws
}

public enum LiveUpdate: Sendable {
    case opened
    case event(Event)
}
