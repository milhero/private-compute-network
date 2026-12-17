import Foundation

/// A submitted job and its current state. Mirrors `api.Job`; only the fields the app shows are kept.
public struct Job: Sendable, Hashable, Identifiable {
    public var id: String
    public var spec: Spec = Spec()
    public var state: JobState = .unknown
    public var device: String?
    public var attempt: Int = 0
    public var submittedBy: String?
    public var commit: String?
    public var dirty: Bool = false
    public var exitCode: Int?
    public var error: String?
    /// The CLI ran the job locally while the hub was unreachable.
    public var local: Bool = false
    public var created: Date?
    public var started: Date?
    public var finished: Date?

    /// The job declaration as written in .pcn.yml, after defaults.
    public struct Spec: Sendable, Hashable {
        public var project: String = ""
        public var name: String = ""
        /// "test", "build" or "video".
        public var kind: String = ""
        public var toolbox: String = ""
        /// Hard limit in seconds; nil when the hub sent none.
        public var timeout: TimeInterval?
        public var cpus: Double = 0
        public var memory: ByteCount = .zero
        public var gpu: Bool = false
    }

    /// Seconds since the job started, or nil before it started.
    public func elapsed(at now: Date) -> TimeInterval? {
        guard let started else { return nil }
        return max(0, (finished ?? now).timeIntervalSince(started))
    }
}

extension Job: Decodable {
    private enum Keys: String, CodingKey {
        case id, spec, state, device, attempt, commit, dirty, error, local, created, started, finished
        case submittedBy = "submitted_by", exitCode = "exit_code"
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: Keys.self)
        // Without an ID a job cannot be tracked across updates, so this one is required.
        id = try c.decode(String.self, forKey: .id)
        spec = c.value(.spec, or: Spec())
        state = c.value(.state, or: .unknown)
        device = c.nonEmptyString(.device)
        attempt = c.value(.attempt, or: 0)
        submittedBy = c.nonEmptyString(.submittedBy)
        commit = c.nonEmptyString(.commit)
        dirty = c.value(.dirty, or: false)
        exitCode = c.optional(.exitCode)
        error = c.nonEmptyString(.error)
        local = c.value(.local, or: false)
        created = c.optional(.created)
        started = c.optional(.started)
        finished = c.optional(.finished)
    }
}

extension Job.Spec: Decodable {
    private enum Keys: String, CodingKey {
        case project, name, kind, toolbox, timeout, resources
    }

    private enum ResourceKeys: String, CodingKey {
        case cpus, memory, gpu
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: Keys.self)
        project = c.value(.project, or: "")
        name = c.value(.name, or: "")
        kind = c.value(.kind, or: "")
        toolbox = c.value(.toolbox, or: "")
        timeout = c.nonEmptyString(.timeout).flatMap(GoDuration.parse)
        if let r = try? c.nestedContainer(keyedBy: ResourceKeys.self, forKey: .resources) {
            cpus = r.value(.cpus, or: 0)
            memory = r.value(.memory, or: .zero)
            gpu = r.value(.gpu, or: false)
        }
    }
}
