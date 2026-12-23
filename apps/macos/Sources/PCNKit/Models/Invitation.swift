import Foundation

/// An invitation for one new device. Mirrors `api.Invitation`; only the fields the app shows are kept.
public struct Invitation: Sendable, Hashable {
    public enum State: String, Sendable {
        /// Waits for a device.
        case open
        /// A device waits and shows its number.
        case answered
        case confirmed
        /// Ended after too many wrong numbers.
        case refused
    }

    public var id: String
    public var state: State = .open
    /// What to type on the new device. Only the answer to the request has it.
    public var code: String?
    /// What the device that answered says about itself.
    public var device: String = ""
    public var system: String = ""
    /// A removed device had the same name; the new one takes its place.
    public var replaces: Bool = false
    public var triesLeft: Int = 0
    public var expires: Date?
}

extension Invitation: Decodable {
    private enum Keys: String, CodingKey {
        case id, state, code, device, system, replaces, expires
        case triesLeft = "tries_left"
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: Keys.self)
        // Without an ID the invitation could be neither confirmed nor withdrawn.
        id = try c.decode(String.self, forKey: .id)
        state = State(rawValue: c.value(.state, or: "")) ?? .open
        code = c.nonEmptyString(.code)
        device = c.value(.device, or: "")
        system = c.value(.system, or: "")
        replaces = c.value(.replaces, or: false)
        triesLeft = c.value(.triesLeft, or: 0)
        expires = c.optional(.expires)
    }
}

/// What a new device is for. The roles are those of `pcn invite` (internal/invite).
public enum DevicePurpose: String, Sendable, CaseIterable, Identifiable {
    case both, run, runApp, send, homeAssistant

    public var id: String { rawValue }

    /// Only a computer somebody works on may add and remove devices.
    public var mayManage: Bool { self == .both || self == .send }

    /// The program that joins: the agent where jobs run, else the command line. Home Assistant asks for the code itself.
    public var program: String? {
        switch self {
        case .both, .run, .runApp: "pcn-agent"
        case .send: "pcn"
        case .homeAssistant: nil
        }
    }

    public func roles(managing: Bool) -> [String] {
        let roles = switch self {
        case .both: ["agent", "client"]
        case .run: ["agent"]
        case .runApp: ["agent", "operator"]
        case .send: ["client"]
        case .homeAssistant: ["observer"]
        }
        return managing && mayManage ? roles + ["admin"] : roles
    }
}
