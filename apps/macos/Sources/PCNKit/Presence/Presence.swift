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
