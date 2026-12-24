import Foundation

/// A registered machine. Mirrors `api.Device`; only the fields the app shows are kept.
public struct Device: Sendable, Hashable, Identifiable {
    public var name: String
    /// The roles of its certificate; empty when the hub sent none.
    public var roles: [String] = []
    public var tags: [String] = []
    /// The only projects whose jobs it takes; empty means all.
    public var projects: [String] = []
    public var os: String = ""
    public var arch: String = ""
    public var online: Bool = false
    public var paused: PauseMode = .off
    /// It computes until a time although something pauses it. Meanwhile `paused` is off: it says what
    /// holds now, and `then` what comes after.
    public var extended: Extension?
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
    /// `blocked` as a code the app translates; nil from older hubs.
    public var blockedReason: Reason?
    /// The hub wakes the device by itself when a job needs it.
    public var autoWake: Bool = false
    /// Set while the device has no room for another job: when it will likely take one again.
    public var busyUntil: Date?

    public var id: String { name }
    public var isVPS: Bool { tags.contains("vps") }

    /// A machine that runs jobs. Identities without the agent role (a command line, Home Assistant)
    /// are not shown as devices.
    public var runsJobs: Bool { roles.isEmpty || roles.contains("agent") }

    /// The exception while it lasts. The hub takes it off the device at its end; until that arrives the
    /// time decides.
    public func extended(at now: Date) -> Extension? {
        extended.flatMap { now < $0.until ? $0 : nil }
    }

    public struct Limits: Sendable, Hashable {
        public var maxJobs: Int = 0
        public var cpus: Double = 0
        public var memory: ByteCount = .zero
        public var gpu: Bool = false
    }

    public struct Load: Sendable, Hashable {
        public var cpuPercent: Double = 0
        /// The load of the graphics processor; nil when the device cannot tell.
        public var gpuPercent: Double?
        public var cores: Int = 0
        public var cpuTemperature: Double?
        public var gpuTemperature: Double?
        public var gpuWatts: Double?
        /// The memory of the PC around a WSL agent; zero when the agent runs on the machine itself.
        public var hostMemFree: ByteCount = .zero
        public var hostMemTotal: ByteCount = .zero
        public var memFree: ByteCount = .zero
        public var memTotal: ByteCount = .zero
        public var diskFree: ByteCount = .zero
        public var cacheUsed: ByteCount = .zero
        /// What each running job uses right now, by job ID; empty from older agents.
        public var jobs: [String: JobUsage] = [:]
    }
}

/// What one job's containers use right now and may use at most. Mirrors `api.JobUsage`.
public struct JobUsage: Sendable, Hashable {
    /// In cores: 2.5 means two and a half cores are busy.
    public var cpus: Double = 0
    public var memory: ByteCount = .zero
    /// 0 when the agent sent no limit.
    public var cpuLimit: Double = 0
    public var memoryLimit: ByteCount = .zero
}

extension JobUsage: Decodable {
    private enum Keys: String, CodingKey {
        case cpus, memory, cpuLimit = "cpu_limit", memoryLimit = "memory_limit"
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: Keys.self)
        cpus = c.value(.cpus, or: 0)
        memory = c.value(.memory, or: .zero)
        cpuLimit = c.value(.cpuLimit, or: 0)
        memoryLimit = c.value(.memoryLimit, or: .zero)
    }
}

extension Device: Decodable {
    private enum Keys: String, CodingKey {
        case name, roles, tags, projects, os, arch, online, paused, blocked, limits, load, running, version, wake
        case extended = "extension"
        case blockedReason = "blocked_reason"
        case lastSeen = "last_seen", busyUntil = "busy_until"
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: Keys.self)
        // A device without a name cannot be shown or addressed, so this one is required.
        name = try c.decode(String.self, forKey: .name)
        roles = c.value(.roles, or: [])
        tags = c.value(.tags, or: [])
        projects = c.value(.projects, or: [])
        os = c.value(.os, or: "")
        arch = c.value(.arch, or: "")
        online = c.value(.online, or: false)
        paused = c.value(.paused, or: .off)
        extended = c.optional(.extended)
        blocked = c.nonEmptyString(.blocked)
        limits = c.value(.limits, or: Limits())
        load = c.value(.load, or: Load())
        running = c.value(.running, or: [])
        version = c.nonEmptyString(.version)
        lastSeen = c.optional(.lastSeen)
        wakeable = c.contains(.wake) && (try? c.decodeNil(forKey: .wake)) == false
        autoWake = (c.optional(.wake) as Wake?)?.auto ?? false
        blockedReason = c.optional(.blockedReason)
        busyUntil = c.optional(.busyUntil)
    }

    /// The `wake` object of a device the hub can wake.
    private struct Wake: Decodable {
        var auto = false
        private enum Keys: String, CodingKey { case auto }
        init(from decoder: any Decoder) throws {
            auto = (try? decoder.container(keyedBy: Keys.self))?.value(.auto, or: false) ?? false
        }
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

extension Device.Load {
    /// The memory of the whole machine, not only of its WSL part.
    public var memory: (free: ByteCount, total: ByteCount) {
        hostMemTotal > .zero ? (hostMemFree, hostMemTotal) : (memFree, memTotal)
    }

    /// The busier of processor and graphics. A device is as slow as its fullest part, so the two
    /// are never averaged: with a full GPU windows stutter however idle the processor is.
    public var busiest: (percent: Double, isGPU: Bool) {
        if let gpuPercent, gpuPercent > cpuPercent { return (gpuPercent, true) }
        return (cpuPercent, false)
    }
}

extension Device.Load: Decodable {
    private enum Keys: String, CodingKey {
        case cpuPercent = "cpu_percent", memFree = "mem_free", memTotal = "mem_total"
        case diskFree = "disk_free", cacheUsed = "cache_used", jobs, sensors, cores
        case hostMemFree = "host_mem_free", hostMemTotal = "host_mem_total"
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: Keys.self)
        cpuPercent = c.value(.cpuPercent, or: 0)
        memFree = c.value(.memFree, or: .zero)
        memTotal = c.value(.memTotal, or: .zero)
        diskFree = c.value(.diskFree, or: .zero)
        cacheUsed = c.value(.cacheUsed, or: .zero)
        jobs = c.value(.jobs, or: [:])
        cores = c.value(.cores, or: 0)
        hostMemFree = c.value(.hostMemFree, or: .zero)
        hostMemTotal = c.value(.hostMemTotal, or: .zero)
        // What the device cannot measure is missing, which is not the same as zero.
        let sensors = c.value(.sensors, or: [String: Double]())
        gpuPercent = sensors["gpu_percent"]
        cpuTemperature = sensors["cpu_temp"]
        gpuTemperature = sensors["gpu_temp"]
        gpuWatts = sensors["gpu_watts"]
    }
}
