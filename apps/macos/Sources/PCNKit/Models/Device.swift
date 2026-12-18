import Foundation

/// A registered machine. Mirrors `api.Device`; only the fields the app shows are kept.
public struct Device: Sendable, Hashable, Identifiable {
    public var name: String
    /// The roles of its certificate; empty when the hub sent none.
    public var roles: [String] = []
    public var tags: [String] = []
    public var os: String = ""
    public var arch: String = ""
    public var online: Bool = false
    public var paused: PauseMode = .off
    /// Why the device takes no work right now, e.g. "gaming" or "on battery".
    public var blocked: String?
    public var limits: Limits = Limits()
    public var load: Load = Load()
    /// IDs of the jobs running on the device.
    public var running: [String] = []
    public var version: String?
    public var lastSeen: Date?
    /// The hub knows how to wake this device (a MAC address is set).
    public var wakeable: Bool = false

    public var id: String { name }
    public var isVPS: Bool { tags.contains("vps") }

    /// A machine that runs jobs. Identities without the agent role (a command line, Home Assistant)
    /// are not shown as devices.
    public var runsJobs: Bool { roles.isEmpty || roles.contains("agent") }

    public struct Limits: Sendable, Hashable {
        public var maxJobs: Int = 0
        public var cpus: Double = 0
        public var memory: ByteCount = .zero
        public var gpu: Bool = false
    }

    public struct Load: Sendable, Hashable {
        public var cpuPercent: Double = 0
        public var memFree: ByteCount = .zero
        public var memTotal: ByteCount = .zero
        public var diskFree: ByteCount = .zero
        public var cacheUsed: ByteCount = .zero
    }
}

extension Device: Decodable {
    private enum Keys: String, CodingKey {
        case name, roles, tags, os, arch, online, paused, blocked, limits, load, running, version, wake
        case lastSeen = "last_seen"
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: Keys.self)
        // A device without a name cannot be shown or addressed, so this one is required.
        name = try c.decode(String.self, forKey: .name)
        roles = c.value(.roles, or: [])
        tags = c.value(.tags, or: [])
        os = c.value(.os, or: "")
        arch = c.value(.arch, or: "")
        online = c.value(.online, or: false)
        paused = c.value(.paused, or: .off)
        blocked = c.nonEmptyString(.blocked)
        limits = c.value(.limits, or: Limits())
        load = c.value(.load, or: Load())
        running = c.value(.running, or: [])
        version = c.nonEmptyString(.version)
        lastSeen = c.optional(.lastSeen)
        wakeable = c.contains(.wake) && (try? c.decodeNil(forKey: .wake)) == false
    }
}

extension Device.Limits: Decodable {
    private enum Keys: String, CodingKey {
        case maxJobs = "max_jobs", cpus, memory, gpu
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: Keys.self)
        maxJobs = c.value(.maxJobs, or: 0)
        cpus = c.value(.cpus, or: 0)
        memory = c.value(.memory, or: .zero)
        gpu = c.value(.gpu, or: false)
    }
}

extension Device.Load: Decodable {
    private enum Keys: String, CodingKey {
        case cpuPercent = "cpu_percent", memFree = "mem_free", memTotal = "mem_total"
        case diskFree = "disk_free", cacheUsed = "cache_used"
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: Keys.self)
        cpuPercent = c.value(.cpuPercent, or: 0)
        memFree = c.value(.memFree, or: .zero)
        memTotal = c.value(.memTotal, or: .zero)
        diskFree = c.value(.diskFree, or: .zero)
        cacheUsed = c.value(.cacheUsed, or: .zero)
    }
}
