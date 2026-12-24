import Foundation

/// What the menu bar icon shows, from the point of view of this Mac.
public enum MenuBarState: Sendable, Equatable, CaseIterable {
    case idle
    case computing
    case paused
    case blocked
    case hubUnreachable
    case agentNotRunning

    /// Problems come first, then what this Mac is doing, then why it would not take work.
    /// A Mac that is paused "after the current job" still shows computing until the job ends.
    public static func derive(connection: ConnectionState, hubReachable: Bool, thisMac: LocalStatus?, runningOnThisMac: Bool) -> MenuBarState {
        switch connection {
        case .starting:
            return .idle
        case .notConfigured, .agentUnreachable, .unauthorized, .agentError:
            return .agentNotRunning
        case .connected:
            break
        }
        guard let thisMac else { return .agentNotRunning }
        if !hubReachable { return .hubUnreachable }
        if runningOnThisMac || !thisMac.running.isEmpty { return .computing }
        if thisMac.paused.isPaused { return .paused }
        if thisMac.blocked != nil { return .blocked }
        return .idle
    }
}

extension MenuBarState {
    /// The template image in the menu bar (Resources/MenuBar): the ring of the logo, with the hub and
    /// the computer filled while computing, with two bars while paused or not taking jobs, and with an
    /// exclamation mark when the hub or the agent cannot be reached.
    public var iconName: String {
        switch self {
        case .idle: "idle"
        case .computing: "computing"
        case .paused, .blocked: "paused"
        case .hubUnreachable, .agentNotRunning: "problem"
        }
    }
}

/// What a device in the list is doing, which decides its mark.
public enum DeviceActivity: Sendable, Equatable {
    case idle
    case computing
    case paused
    case blocked
    case offline

    public init(_ device: Device) {
        if !device.online {
            self = .offline
        } else if !device.running.isEmpty {
            self = .computing
        } else if device.paused.isPaused {
            self = .paused
        } else if device.blocked != nil {
            self = .blocked
        } else {
            self = .idle
        }
    }
}
