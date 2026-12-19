import CoreGraphics
import Foundation

/// The signed-in session as the app sees it, for `POST /v1/local/presence`. The agent decides from it
/// whether someone works at the Mac (idle under two minutes) or plays (a full-screen app).
public struct PresenceReport: Sendable, Hashable {
    public var fullscreen: Bool
    /// Time since the last keyboard or mouse input.
    public var idle: TimeInterval

    public init(fullscreen: Bool, idle: TimeInterval) {
        self.fullscreen = fullscreen
        self.idle = idle
    }

    /// `{"fullscreen": true, "idle": "90s"}`; the Mac agent measures its own load, so no host CPU is sent.
    public func json() -> Data {
        let body: [String: Any] = ["fullscreen": fullscreen, "idle": "\(Int(max(0, idle).rounded(.down)))s"]
        return (try? JSONSerialization.data(withJSONObject: body, options: [.sortedKeys])) ?? Data("{}".utf8)
    }
}

/// Reads the signed-in session: idle time and whether a full-screen app is in front.
public protocol PresenceSource: Sendable {
    /// The current reading, or nil when the system would not say.
    func sample() -> PresenceReport?
}

/// Tells the agent every 20 seconds, while it is reachable, whether a full-screen app is in front
/// and how long the user has been idle. The agent counts a report for a minute; it stops new jobs
/// while a game runs and never puts a Mac to sleep that someone uses (see docs/power.md).
public struct PresenceReporter: Sendable {
    public static let interval: Duration = .seconds(20)

    private let backend: any Backend
    private let source: any PresenceSource
    private let isAgentReachable: @Sendable () async -> Bool

    public init(backend: any Backend, source: any PresenceSource, isAgentReachable: @escaping @Sendable () async -> Bool) {
        self.backend = backend
        self.source = source
        self.isAgentReachable = isAgentReachable
    }

    /// Reports until the task is cancelled. Failures are expected while the agent restarts and
    /// are not retried early.
    public func run() async {
        while !Task.isCancelled {
            _ = await reportOnce()
            try? await Task.sleep(for: Self.interval)
        }
    }

    /// Sends one report if the agent is reachable. Returns true when the agent took it.
    public func reportOnce() async -> Bool {
        guard await isAgentReachable(), let report = source.sample() else { return false }
        do {
            try await backend.sendPresence(report)
            return true
        } catch {
            return false
        }
    }
}

/// Whether a window covers a whole screen, as a full-screen game or video does. A maximised
/// window leaves the menu bar free and does not count.
public enum FullscreenCheck {
    /// Windows and screens in the same global coordinates (Core Graphics: origin top left).
    public static func covers(windows: [CGRect], screens: [CGRect]) -> Bool {
        windows.contains { window in screens.contains { window.insetBy(dx: -0.5, dy: -0.5).contains($0) } }
    }
}
