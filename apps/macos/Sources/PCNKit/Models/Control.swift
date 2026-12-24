import Foundation

/// An exception from pausing: the device computes until a time, whatever pauses it meanwhile, such
/// as a home automation at night. Mirrors `api.Extension`.
public struct Extension: Sendable, Hashable {
    public var until: Date
    /// The device that asked for it; nil when the hub did not say.
    public var by: String?
    /// The pause that takes over at the end; off when the device just carries on.
    public var then: PauseMode = .off
}

extension Extension: Decodable {
    private enum Keys: String, CodingKey {
        case until, by, then
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: Keys.self)
        // Without an end it is no exception; the device then has none.
        until = try c.decode(Date.self, forKey: .until)
        by = c.nonEmptyString(.by)
        then = c.value(.then, or: .off)
    }
}

/// What a person decided about where and when a waiting job runs. Mirrors `api.Placement`.
public struct Placement: Sendable, Hashable {
    /// Everything is left to the hub.
    public static let none = Placement()

    /// The only device the job may run on; nil leaves the choice to the hub.
    public var device: String?
    /// Start on `device` although it is paused, in use or full.
    public var force: Bool
    /// Before all other waiting jobs.
    public var first: Bool
    /// The device the decision came from; nil when the job was submitted for that device.
    public var by: String?

    public init(device: String? = nil, force: Bool = false, first: Bool = false, by: String? = nil) {
        self.device = device
        self.force = force
        self.first = first
        self.by = by
    }
}

extension Placement: Decodable {
    private enum Keys: String, CodingKey {
        case device, force, first, by
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: Keys.self)
        self.init(device: c.nonEmptyString(.device), force: c.value(.force, or: false),
                  first: c.value(.first, or: false), by: c.nonEmptyString(.by))
    }
}
