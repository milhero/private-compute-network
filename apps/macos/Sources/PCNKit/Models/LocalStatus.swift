import Foundation

/// What the local agent reports about this Mac. Served by `GET /v1/local/status`,
/// which answers even when the hub is unreachable.
public struct LocalStatus: Sendable, Hashable {
    /// Name of this Mac in the network.
    public var device: String
    public var agentVersion: String?
    public var hubReachable: Bool = false
    public var paused: PauseMode = .off
    /// Why this Mac takes no work right now, e.g. "on battery".
    public var blocked: String?
    public var power: Power = .unknown
    /// Jobs running on this Mac.
    public var running: [Job] = []
    public var cacheUsed: ByteCount = .zero
    public var cacheLimit: ByteCount = .zero
    /// The hub the agent talks to; nil from older agents.
    public var hub: String?
    /// When the hub last became reachable; nil while it is not.
    public var connectedSince: Date?
    /// `blocked` as a code the app translates; nil from older agents.
    public var blockedReason: Reason?

    public enum Power: String, Sendable, Hashable {
        case ac
        case battery
        case unknown = ""
    }
}

extension LocalStatus: Decodable {
    private enum Keys: String, CodingKey {
        case device, paused, blocked, power, running
        case agentVersion = "agent_version", hubReachable = "hub_reachable"
        case cacheUsed = "cache_used", cacheLimit = "cache_limit"
        case hub
        case connectedSince = "connected_since", blockedReason = "blocked_reason"
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: Keys.self)
        device = c.value(.device, or: "")
        agentVersion = c.nonEmptyString(.agentVersion)
        hubReachable = c.value(.hubReachable, or: false)
        paused = c.value(.paused, or: .off)
        blocked = c.nonEmptyString(.blocked)
        power = c.nonEmptyString(.power).flatMap(Power.init(rawValue:)) ?? .unknown
        running = c.lossyList(.running)
        cacheUsed = c.value(.cacheUsed, or: .zero)
        cacheLimit = c.value(.cacheLimit, or: .zero)
        hub = c.nonEmptyString(.hub)
        connectedSince = c.optional(.connectedSince)
        blockedReason = c.optional(.blockedReason)
    }
}
