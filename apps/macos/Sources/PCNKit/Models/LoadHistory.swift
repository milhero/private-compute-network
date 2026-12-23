import Foundation

/// The load of every device over the last minutes, one point per minute. Mirrors `api.LoadHistory`.
public struct LoadHistory: Sendable, Hashable {
    public static let empty = LoadHistory()

    public var minutes: Int = 0
    public var devices: [String: [LoadPoint]] = [:]

    public init(minutes: Int = 0, devices: [String: [LoadPoint]] = [:]) {
        self.minutes = minutes
        self.devices = devices
    }
}

public struct LoadPoint: Sendable, Hashable, Decodable {
    public var at: Date
    /// Of the busiest part, processor or graphics; of the processor alone from older hubs.
    public var percent: Double

    public init(at: Date, percent: Double) {
        self.at = at
        self.percent = percent
    }

    private enum Keys: String, CodingKey {
        case at
        case cpuPercent = "cpu_percent", busiestPercent = "busiest_percent"
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: Keys.self)
        at = try c.decode(Date.self, forKey: .at)
        percent = c.optional(.busiestPercent) ?? c.value(.cpuPercent, or: 0)
    }
}

extension LoadHistory: Decodable {
    private enum Keys: String, CodingKey { case minutes, devices }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: Keys.self)
        minutes = c.value(.minutes, or: 0)
        // Go sends a device without points as null.
        let lists: [String: LossyList<LoadPoint>?] = c.value(.devices, or: [:])
        devices = lists.mapValues { $0?.elements ?? [] }
    }
}
