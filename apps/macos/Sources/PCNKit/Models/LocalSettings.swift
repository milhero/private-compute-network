import Foundation

/// What this Mac does while someone uses it.
public enum WhileActive: String, Sendable, Hashable, CaseIterable, Decodable {
    /// Office work slows nothing; games and a busy GPU still keep new jobs away.
    case full
    /// Jobs run throttled and at low priority while someone works at the Mac.
    case gentle
    /// No new job starts while someone works at the Mac.
    case away
}

/// The device settings the agent lets the app change, with the bounds of this device.
public struct LocalSettings: Sendable, Hashable {
    public var whileActive: WhileActive = .full
    /// The modes this device supports, in order.
    public var modes: [WhileActive] = []
    public var limits = LocalLimits()
    public var cacheLimit: ByteCount = .zero
    public var hardware = LocalHardware()

    public init(whileActive: WhileActive = .full, modes: [WhileActive] = [], limits: LocalLimits = LocalLimits(),
                cacheLimit: ByteCount = .zero, hardware: LocalHardware = LocalHardware()) {
        self.whileActive = whileActive
        self.modes = modes
        self.limits = limits
        self.cacheLimit = cacheLimit
        self.hardware = hardware
    }
}

public struct LocalLimits: Sendable, Hashable, Decodable {
    public var cpus: Double = 0
    public var memory: ByteCount = .zero
    public var gpu: Bool = false

    public init(cpus: Double = 0, memory: ByteCount = .zero, gpu: Bool = false) {
        self.cpus = cpus
        self.memory = memory
        self.gpu = gpu
    }

    private enum Keys: String, CodingKey { case cpus, memory, gpu }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: Keys.self)
        cpus = c.value(.cpus, or: 0)
        memory = c.value(.memory, or: .zero)
        gpu = c.value(.gpu, or: false)
    }
}

/// What the agent sees of this device.
public struct LocalHardware: Sendable, Hashable, Decodable {
    public var cpus: Int = 0
    public var memory: ByteCount = .zero
    public var gpu: Bool = false
    public var diskFree: ByteCount = .zero
    public var cacheUsed: ByteCount = .zero

    public init(cpus: Int = 0, memory: ByteCount = .zero, gpu: Bool = false,
                diskFree: ByteCount = .zero, cacheUsed: ByteCount = .zero) {
        self.cpus = cpus
        self.memory = memory
        self.gpu = gpu
        self.diskFree = diskFree
        self.cacheUsed = cacheUsed
    }

    private enum Keys: String, CodingKey {
        case cpus, memory, gpu
        case diskFree = "disk_free", cacheUsed = "cache_used"
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: Keys.self)
        cpus = c.value(.cpus, or: 0)
        memory = c.value(.memory, or: .zero)
        gpu = c.value(.gpu, or: false)
        diskFree = c.value(.diskFree, or: .zero)
        cacheUsed = c.value(.cacheUsed, or: .zero)
    }
}

extension LocalSettings: Decodable {
    private enum Keys: String, CodingKey {
        case modes, limits, hardware
        case whileActive = "while_active", cacheLimit = "cache_limit"
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: Keys.self)
        whileActive = c.value(.whileActive, or: .full)
        // Modes this app version does not know are left out.
        modes = c.lossyList(.modes)
        limits = c.value(.limits, or: LocalLimits())
        cacheLimit = c.value(.cacheLimit, or: .zero)
        hardware = c.value(.hardware, or: LocalHardware())
    }
}

/// A change to the device settings; only the fields that are set are sent.
public struct LocalSettingsUpdate: Sendable, Hashable {
    public var whileActive: WhileActive?
    public var cpus: Double?
    public var memory: ByteCount?
    public var gpu: Bool?
    public var cacheLimit: ByteCount?

    public init(whileActive: WhileActive? = nil, cpus: Double? = nil, memory: ByteCount? = nil,
                gpu: Bool? = nil, cacheLimit: ByteCount? = nil) {
        self.whileActive = whileActive
        self.cpus = cpus
        self.memory = memory
        self.gpu = gpu
        self.cacheLimit = cacheLimit
    }

    /// The body of `PUT /v1/local/settings`.
    public func json() -> Data {
        var body: [String: Any] = [:]
        if let whileActive { body["while_active"] = whileActive.rawValue }
        var limits: [String: Any] = [:]
        if let cpus { limits["cpus"] = cpus }
        if let memory { limits["memory"] = memory.bytes }
        if let gpu { limits["gpu"] = gpu }
        if !limits.isEmpty { body["limits"] = limits }
        if let cacheLimit { body["cache_limit"] = cacheLimit.bytes }
        return (try? JSONSerialization.data(withJSONObject: body, options: [.sortedKeys])) ?? Data("{}".utf8)
    }
}
