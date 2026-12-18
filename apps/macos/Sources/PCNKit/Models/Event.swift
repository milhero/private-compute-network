import Foundation

/// One message of the live stream (`GET /v1/events`). Mirrors `api.Event`.
public struct Event: Sendable, Hashable {
    public var kind: Kind
    public var at: Date?
    public var device: Device?
    public var job: Job?

    public enum Kind: Sendable, Hashable {
        case deviceUpdated
        case jobUpdated
        /// A type this app does not know yet; ignored.
        case other(String)

        init(_ raw: String) {
            switch raw {
            case "device.updated": self = .deviceUpdated
            case "job.updated": self = .jobUpdated
            default: self = .other(raw)
            }
        }
    }
}

extension Event: Decodable {
    private enum Keys: String, CodingKey {
        case type, at, device, job
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: Keys.self)
        kind = Kind(c.value(.type, or: ""))
        at = c.optional(.at)
        device = c.optional(.device)
        job = c.optional(.job)
    }
}

/// The body of every non-2xx response. Mirrors `api.APIError`.
public struct APIError: Sendable, Hashable, Decodable, Error {
    public var code: String
    public var message: String
    /// A message per field the agent refused, e.g. `{"limits.cpus": "must be from 1 to 12"}`.
    public var fields: [String: String] = [:]

    public init(code: String, message: String, fields: [String: String] = [:]) {
        self.code = code
        self.message = message
        self.fields = fields
    }

    private enum Keys: String, CodingKey { case code, message, fields }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: Keys.self)
        code = try c.decode(String.self, forKey: .code)
        message = c.value(.message, or: "")
        fields = c.value(.fields, or: [:])
    }

    public static let hubUnreachable = "hub_unreachable"
}
