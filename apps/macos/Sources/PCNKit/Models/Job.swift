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
    /// The job whose result this one took instead of running, so it has no device; nil when it ran.
    public var reused: String?
    public var created: Date?
    public var started: Date?
    public var finished: Date?
    /// Run time in seconds the hub expected when it gave the job to a device.
    public var forecast: TimeInterval?
    /// Why a queued job has no device yet ("busy", "too little memory").
    public var waiting: String?
    /// For a job that has not finished: when it would be done on each device, best first.
    public var estimates: [DeviceEstimate] = []
    /// What the hub expected of every device when it assigned the job; it stays with a finished
    /// job. Empty before that and from older hubs.
    public var comparison: [DeviceEstimate] = []
    /// `waiting` as a code the app translates; nil from older hubs.
    public var waitingReason: Reason?
    /// What a person decided about where and when it runs; nil when everything is left to the hub.
    public var placement: Placement?
    /// How long the job's command ran (the run phase only), once it finished.
    public var runTime: TimeInterval?
    /// The device the reason to wait is about, which will likely take the job; nil when it holds for all.
    public var waitingDevice: String?
    /// When a job that runs will likely be done, and at the latest in nine of ten cases; nil from older
    /// hubs. Like the estimates only the job list carries them.
    public var ends: Date?
    public var endsLate: Date?
    /// What the hub plans with instead of what the job asks for; nil while no run has shown it.
    public var needs: Needs?

    /// What the hub plans with for a job, next to what the job asks for, services included. Mirrors
    /// `api.Uses`; 0 is unknown.
    public struct Needs: Sendable, Hashable {
        public var cpus: Double = 0
        public var memory: ByteCount = .zero
        public var asksCPUs: Double = 0
        public var asksMemory: ByteCount = .zero
    }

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
        /// Number of parts of a split job; 0 or 1 when not split.
        public var shards: Int = 0
        /// The part this job runs, 1...shards.
        public var shard: Int = 0

        /// The job name, with the part for a split job ("api 2/4"), like `JobSpec.Label` in Go.
        public var label: String {
            shards > 1 && shard > 0 ? "\(name) \(shard)/\(shards)" : name
        }
    }

    /// Seconds since the job started, or nil before it started and when it never ran.
    public func elapsed(at now: Date) -> TimeInterval? {
        guard let started, reused == nil else { return nil }
        return max(0, (finished ?? now).timeIntervalSince(started))
    }

    /// The forecast for the device that runs the job, as things are there now; nil when it has none.
    public var ownEstimate: DeviceEstimate? {
        device.flatMap { device in estimates.first { $0.device == device } }
    }

    /// Seconds left: as the hub says, which goes by earlier runs that took as long as this one already
    /// does, else what is left of the forecast. Nil without one, before the start, and once it is used
    /// up: "left" would be a guess then.
    public func remaining(at now: Date) -> TimeInterval? {
        let left: TimeInterval
        if let end = expectedEnd {
            left = end.timeIntervalSince(now)
        } else if let forecast, let elapsed = elapsed(at: now) {
            left = forecast - elapsed
        } else {
            return nil
        }
        return left > 0 ? left : nil
    }

    /// The job started and runs longer than anyone can tell.
    public func pastForecast(at now: Date) -> Bool {
        if let end = expectedEnd { return end <= now }
        guard let forecast, forecast > 0, let elapsed = elapsed(at: now) else { return false }
        return elapsed >= forecast
    }

    /// The end the hub expects, while the job runs.
    private var expectedEnd: Date? { state.isActive && started != nil ? ends : nil }

    /// What to show about the devices: every device for a job that waits, the other devices for
    /// one that already has a device. Nil when there is nothing to show.
    public var outlook: Outlook? {
        guard !state.isTerminal else { return nil }
        let elsewhere = device != nil && state.isActive
        let shown = estimates.filter { !elsewhere || $0.device != device }
        let outlook = Outlook(
            elsewhere: elsewhere,
            options: shown.filter(\.eligible),
            unavailable: shown.filter { !$0.eligible })
        return outlook.options.isEmpty && outlook.unavailable.isEmpty ? nil : outlook
    }

    public struct Outlook: Sendable, Hashable {
        /// The job runs already; the devices listed are the alternatives.
        public var elsewhere: Bool
        /// Devices that could run the job, best first.
        public var options: [DeviceEstimate]
        /// Devices that cannot, each with its reason.
        public var unavailable: [DeviceEstimate]
    }
}

extension Job: Decodable {
    private enum Keys: String, CodingKey {
        case id, spec, state, device, attempt, commit, dirty, error, local, reused, created, started, finished
        case forecast, waiting, estimates, comparison, timings, placement, ends, uses
        case waitingReason = "waiting_reason", waitingDevice = "waiting_device", endsLate = "ends_late"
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
        reused = c.nonEmptyString(.reused)
        created = c.optional(.created)
        started = c.optional(.started)
        finished = c.optional(.finished)
        forecast = c.nonEmptyString(.forecast).flatMap(GoDuration.parse)
        waiting = c.nonEmptyString(.waiting)
        estimates = c.lossyList(.estimates)
        comparison = c.lossyList(.comparison)
        waitingReason = c.optional(.waitingReason)
        placement = c.optional(.placement)
        runTime = (c.optional(.timings) as Timings?)?.run
        waitingDevice = c.nonEmptyString(.waitingDevice)
        ends = c.optional(.ends)
        endsLate = c.optional(.endsLate)
        needs = c.optional(.uses)
    }

    /// The phases of a finished job; only the run phase is used.
    private struct Timings: Decodable {
        var run: TimeInterval?
        private enum Keys: String, CodingKey { case run }
        init(from decoder: any Decoder) throws {
            run = (try? decoder.container(keyedBy: Keys.self))?.nonEmptyString(.run).flatMap(GoDuration.parse)
        }
    }
}

extension Job.Needs: Decodable {
    private enum Keys: String, CodingKey {
        case cpus, memory, asksCPUs = "asks_cpus", asksMemory = "asks_memory"
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: Keys.self)
        cpus = c.value(.cpus, or: 0)
        memory = c.value(.memory, or: .zero)
        asksCPUs = c.value(.asksCPUs, or: 0)
        asksMemory = c.value(.asksMemory, or: .zero)
    }
}

extension Job.Spec: Decodable {
    private enum Keys: String, CodingKey {
        case project, name, kind, toolbox, timeout, resources, shards, shard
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
        shards = c.value(.shards, or: 0)
        shard = c.value(.shard, or: 0)
        if let r = try? c.nestedContainer(keyedBy: ResourceKeys.self, forKey: .resources) {
            cpus = r.value(.cpus, or: 0)
            memory = r.value(.memory, or: .zero)
            gpu = r.value(.gpu, or: false)
        }
    }
}
