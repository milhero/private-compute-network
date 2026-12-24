import Foundation

/// A small simulated network: a VPS, a desktop PC and this Mac, with jobs that
/// are submitted, scheduled, run and finish over time. Used with `--mock` so
/// the UI can be checked without a hub. Time is passed in, which keeps the
/// simulation deterministic for tests.
struct MockWorld {
    static let thisMac = "macbook-pro"
    static let vps = "vps"
    static let pc = "desktop-pc"
    /// A device that was registered but never came online (busy layout).
    static let workshop = "workshop-render-node-in-the-garage"
    static let laptop = "gaming-laptop"

    /// How full the simulated network is.
    enum Layout: Sendable {
        /// Three devices and a few jobs.
        case normal
        /// Five devices, one never set up, fifty waiting jobs and very long names.
        case busy
        /// Only this Mac, no jobs at all.
        case empty
    }

    var devices: [Device]
    var jobs: [Job] = []
    /// Jobs that finished before the simulation started, over the last 30 days.
    var history: [Job] = []
    var blockedReason: String?
    var layout: Layout
    let startedAt: Date
    /// The device settings of this Mac as the agent keeps them.
    var localSettings = LocalSettings(
        whileActive: .full, modes: [.full, .gentle, .away],
        limits: LocalLimits(cpus: 8, memory: ByteCount(12 << 30), gpu: false),
        cacheLimit: ByteCount(20 << 30),
        hardware: LocalHardware(cpus: 10, memory: ByteCount(16 << 30), gpu: false,
                                diskFree: ByteCount(180 << 30), cacheUsed: ByteCount(3_400_000_000)))
    var durations: [String: TimeInterval] = [:]
    private var assignedAt: [String: Date] = [:]
    private var nextSubmission: Date
    private var wakeAt: Date?
    /// The PC goes back to sleep after this long without work.
    private static let pcSleepsAfter: TimeInterval = 240
    private var pcIdleSince: Date?
    var rng: SplitMix64

    init(now: Date, seed: UInt64 = UInt64(Date.now.timeIntervalSince1970), blockedReason: String? = nil,
         paused: PauseMode = .off, layout: Layout = .normal) {
        rng = SplitMix64(seed: seed)
        self.blockedReason = blockedReason
        self.layout = layout
        startedAt = now
        nextSubmission = now.addingTimeInterval(15)
        devices = [
            Device(name: Self.vps, tags: ["vps"], os: "linux", arch: "amd64", online: true,
                   limits: .init(maxJobs: 1, cpus: 4, memory: ByteCount(8 << 30)),
                   load: .init(cpuPercent: 8, memFree: ByteCount(6 << 30), memTotal: ByteCount(8 << 30)),
                   version: "0.2.0", lastSeen: now),
            Device(name: Self.pc, os: "linux", arch: "amd64", online: false,
                   limits: .init(maxJobs: 3, cpus: 16, memory: ByteCount(32 << 30), gpu: true),
                   version: "0.2.0", lastSeen: now.addingTimeInterval(-2 * 3600), wakeable: true),
            Device(name: Self.thisMac, os: "darwin", arch: "arm64", online: true, paused: paused, blocked: blockedReason,
                   limits: .init(maxJobs: 1, cpus: 8, memory: ByteCount(12 << 30)),
                   load: .init(cpuPercent: 12, memFree: ByteCount(9 << 30), memTotal: ByteCount(16 << 30)),
                   version: "0.2.0", lastSeen: now,
                   blockedReason: blockedReason.map { Reason(code: "other", args: ["text": $0]) }),
        ]
        switch layout {
        case .empty:
            devices.removeAll { $0.name != Self.thisMac }
        case .busy:
            devices += [
                Device(name: Self.workshop, os: "linux", arch: "amd64"),
                Device(name: Self.laptop, os: "linux", arch: "amd64", online: true, blocked: "gaming",
                       limits: .init(maxJobs: 1, cpus: 8, memory: ByteCount(16 << 30), gpu: true),
                       load: .init(cpuPercent: 71, memFree: ByteCount(4 << 30), memTotal: ByteCount(16 << 30)),
                       version: "0.2.0", lastSeen: now, blockedReason: Reason(code: "gaming")),
            ]
            seedJobs(now: now, macIsFree: blockedReason == nil && !paused.isPaused)
            seedQueue(now: now)
            seedHistory(now: now, perDay: 6...14)
        case .normal:
            seedJobs(now: now, macIsFree: blockedReason == nil && !paused.isPaused)
            seedHistory(now: now, perDay: 2...8)
        }
    }

    /// A believable starting point: two jobs running, two waiting, a few finished.
    private mutating func seedJobs(now: Date, macIsFree: Bool) {
        add(job("api-tests", project: "example", kind: "test", timeout: 1800, state: .succeeded,
                created: now - 1500, started: now - 1490, finished: now - 1260, on: Self.vps), duration: 0)
        add(job("lint", project: "web", kind: "test", timeout: 600, state: .failed,
                created: now - 900, started: now - 895, finished: now - 860, on: Self.thisMac), duration: 0)
        add(job("api-tests", project: "example", kind: "test", timeout: 1800, state: .running,
                created: now - 190, started: now - 184, on: Self.vps), duration: 330)
        if macIsFree {
            add(job("build", project: "web", kind: "build", timeout: 1200, state: .running,
                    created: now - 50, started: now - 42, on: Self.thisMac), duration: 150)
        }
        add(job("e2e", project: "web", kind: "test", timeout: 2700, state: .queued, created: now - 35), duration: 140)
        add(job("render-intro", project: "channel", kind: "video", timeout: 7200, state: .queued,
                created: now - 20, gpu: true), duration: 240)
    }

    // MARK: Simulation

    /// Advances the world to `now` and returns the events for everything that changed.
    mutating func advance(to now: Date) -> [Event] {
        var changedJobs: Set<String> = []
        var changedDevices: Set<String> = []

        if let wakeAt, now >= wakeAt, let i = index(of: Self.pc) {
            devices[i].online = true
            devices[i].lastSeen = now
            self.wakeAt = nil
            pcIdleSince = now
            changedDevices.insert(Self.pc)
        }
        if let i = index(of: Self.pc), devices[i].online {
            if !devices[i].running.isEmpty {
                pcIdleSince = nil
            } else if let idle = pcIdleSince, now.timeIntervalSince(idle) >= Self.pcSleepsAfter {
                devices[i].online = false
                devices[i].load.cpuPercent = 0
                pcIdleSince = nil
                changedDevices.insert(Self.pc)
            } else if pcIdleSince == nil {
                pcIdleSince = now
            }
        }

        for d in devices.indices {
            // An exception that is over: the pause it held back takes effect.
            guard let over = devices[d].extended, devices[d].extended(at: now) == nil else { continue }
            devices[d].extended = nil
            devices[d].paused = over.then
            changedDevices.insert(devices[d].name)
        }

        for i in jobs.indices where jobs[i].state.isActive {
            let id = jobs[i].id
            if jobs[i].state == .assigned {
                // Fetching snapshot and toolbox takes a moment.
                if now.timeIntervalSince(assignedAt[id] ?? now) >= 2 {
                    jobs[i].state = .running
                    jobs[i].started = now
                    changedJobs.insert(id)
                }
            } else if let started = jobs[i].started, now.timeIntervalSince(started) >= durations[id, default: 60] {
                let failed = Double.random(in: 0..<1, using: &rng) < 0.15
                jobs[i].state = failed ? .failed : .succeeded
                jobs[i].exitCode = failed ? 1 : 0
                jobs[i].finished = now
                jobs[i].runTime = now.timeIntervalSince(started)
                changedJobs.insert(id)
                if let device = jobs[i].device, let d = index(of: device) {
                    devices[d].running.removeAll { $0 == id }
                    changedDevices.insert(device)
                }
            }
        }

        if now >= nextSubmission, layout != .empty {
            if jobs.filter({ $0.state == .queued }).count < 4 {
                let submitted = randomJob(now: now)
                changedJobs.insert(submitted)
            }
            nextSubmission = now.addingTimeInterval(.random(in: 10...24, using: &rng))
        }

        for (job, device) in schedule(now: now) {
            changedJobs.insert(job)
            changedDevices.insert(device)
        }

        updateLoads(now: now)
        return changedDevices.compactMap { name in device(name).map { Event(kind: .deviceUpdated, at: now, device: $0) } }
            + changedJobs.compactMap { id in jobs.first { $0.id == id }.map { Event(kind: .jobUpdated, at: now, job: $0) } }
    }

    /// Assigns waiting jobs to free devices, preferring home machines over the VPS. What a person
    /// decided comes first: the order, the device, and starting there although it takes no jobs.
    private mutating func schedule(now: Date) -> [(job: String, device: String)] {
        var assigned: [(String, String)] = []
        func rank(_ j: Int) -> (Int, Int) { (jobs[j].placement?.first == true ? 0 : 1, j) }
        for j in jobs.indices.filter({ jobs[$0].state == .queued }).sorted(by: { rank($0) < rank($1) }) {
            let placement = jobs[j].placement ?? .none
            if placement.device == Self.pc, wakeAt == nil { wake(Self.pc, now: now) }
            let candidates = devices.indices.filter { d in
                let device = devices[d]
                let takesJobs = !device.paused.isPaused && device.blocked == nil && device.running.count < device.limits.maxJobs
                return device.online && (takesJobs || placement.force) && (!jobs[j].spec.gpu || device.limits.gpu)
                    && (placement.device == nil || placement.device == device.name)
            }
            guard let d = candidates.min(by: { devices[$0].isVPS == devices[$1].isVPS
                ? devices[$0].running.count < devices[$1].running.count
                : !devices[$0].isVPS }) else { continue }
            jobs[j].state = .assigned
            jobs[j].device = devices[d].name
            devices[d].running.append(jobs[j].id)
            assignedAt[jobs[j].id] = now
            assigned.append((jobs[j].id, devices[d].name))
        }
        return assigned
    }

    private mutating func updateLoads(now: Date) {
        for d in devices.indices where devices[d].online {
            let busy = Double(devices[d].running.count) / Double(max(devices[d].limits.maxJobs, 1))
            let target = 6 + busy * 78
            let noise = Double.random(in: -4...4, using: &rng)
            devices[d].load.cpuPercent = min(100, max(1, devices[d].load.cpuPercent * 0.6 + (target + noise) * 0.4))
            devices[d].lastSeen = now
        }
    }

    private mutating func randomJob(now: Date) -> String {
        let templates: [(name: String, project: String, kind: String, timeout: TimeInterval, duration: ClosedRange<Double>)] = [
            ("api-tests", "example", "test", 1800, 60...150),
            ("unit", "web", "test", 900, 30...80),
            ("e2e", "web", "test", 2700, 90...200),
            ("build", "web", "build", 1200, 60...140),
            ("release", "example", "build", 1800, 80...160),
            ("render-intro", "channel", "video", 7200, 150...300),
        ]
        // Only one GPU job waits at a time, so a sleeping PC cannot clog the whole queue.
        let gpuJobWaiting = jobs.contains { $0.state == .queued && $0.spec.gpu }
        let choices = templates.filter { !gpuJobWaiting || $0.kind != "video" }
        let t = choices[Int.random(in: 0..<choices.count, using: &rng)]
        let new = job(t.name, project: t.project, kind: t.kind, timeout: t.timeout, state: .queued,
                      created: now, gpu: t.kind == "video")
        add(new, duration: .random(in: t.duration, using: &rng))
        return new.id
    }

    // MARK: Actions

    /// "now" sends the device's running jobs back to the queue; "after-job" lets them finish. During an
    /// exception "after-job" waits for its end, and "now" ends it.
    mutating func setPause(_ mode: PauseMode, of name: String = thisMac, now: Date) -> [Event] {
        guard let d = index(of: name) else { return [] }
        if mode != .now, devices[d].extended(at: now) != nil {
            devices[d].extended?.then = mode
        } else {
            devices[d].extended = nil
            devices[d].paused = mode
        }
        var events: [Event] = []
        if mode == .now {
            for id in devices[d].running {
                guard let j = jobs.firstIndex(where: { $0.id == id }) else { continue }
                jobs[j].state = .queued
                jobs[j].device = nil
                jobs[j].started = nil
                jobs[j].attempt += 1
                events.append(Event(kind: .jobUpdated, at: now, job: jobs[j]))
            }
            devices[d].running = []
        }
        events.insert(Event(kind: .deviceUpdated, at: now, device: devices[d]), at: 0)
        return events
    }

    /// Lets a device compute until a time; a pause waits until then. Nil ends that.
    mutating func extend(_ name: String, until: Date?, now: Date) -> [Event] {
        guard let d = index(of: name) else { return [] }
        let then = devices[d].extended?.then ?? devices[d].paused
        if let until {
            // What it starts meanwhile may finish, so "paused now" comes back as "after the job".
            devices[d].extended = Extension(until: until, by: Self.thisMac, then: then.isPaused ? .afterJob : .off)
            devices[d].paused = .off
        } else {
            devices[d].extended = nil
            devices[d].paused = then
        }
        return [Event(kind: .deviceUpdated, at: now, device: devices[d])]
    }

    /// Takes a person's decision about a waiting job, as the hub does.
    mutating func place(_ id: String, _ placement: Placement, now: Date) throws(BackendError) -> [Event] {
        guard let j = jobs.firstIndex(where: { $0.id == id }) else { throw .server(status: 404, code: "not_found") }
        guard jobs[j].state == .queued else { throw .server(status: 409, code: "conflict") }
        if let name = placement.device {
            guard let device = device(name) else { throw .server(status: 404, code: "not_found") }
            if jobs[j].spec.gpu && !device.limits.gpu {
                throw .notPossible(Reason(code: "no_gpu"), message: "\(jobs[j].spec.label) cannot run on \(name): no GPU")
            }
        }
        jobs[j].placement = placement == .none ? nil
            : Placement(device: placement.device, force: placement.force, first: placement.first, by: Self.thisMac)
        return [Event(kind: .jobUpdated, at: now, job: jobs[j])]
    }

    /// The PC answers a wake-on-LAN packet a few seconds later.
    mutating func wake(_ name: String, now: Date) {
        guard name == Self.pc, device(name)?.online == false else { return }
        wakeAt = now.addingTimeInterval(4)
    }

    var thisMacStatus: LocalStatus {
        let me = device(Self.thisMac)
        return LocalStatus(
            device: Self.thisMac,
            agentVersion: "0.2.0",
            hubReachable: true,
            paused: me?.paused ?? .off,
            blocked: blockedReason,
            power: blockedReason == nil ? .ac : .battery,
            running: jobs.filter { $0.device == Self.thisMac && $0.state.isActive },
            cacheUsed: localSettings.hardware.cacheUsed,
            cacheLimit: localSettings.cacheLimit,
            hub: "https://hub.example:8443",
            connectedSince: startedAt.addingTimeInterval(-2 * 3600),
            blockedReason: me?.blockedReason
        )
    }

    // MARK: Helpers

    func device(_ name: String) -> Device? { devices.first { $0.name == name } }
    func index(of name: String) -> Int? { devices.firstIndex { $0.name == name } }

    /// The jobs as the hub lists them: open ones carry a forecast per device, best first.
    func listedJobs() -> [Job] {
        jobs.map { job in
            var job = job
            guard !job.state.isTerminal else { return job }
            let run = durations[job.id, default: 120]
            if job.state.isActive { job.forecast = run }
            job.estimates = devices.map { estimate(job, run: run, on: $0) }
                .sorted { ($0.eligible ? 0 : 1, $0.finish ?? 0) < ($1.eligible ? 0 : 1, $1.finish ?? 0) }
            if job.state.isActive { job.comparison = job.estimates }
            if job.state == .queued, job.waitingReason == nil {
                let fits = job.estimates.contains(where: \.eligible)
                job.waiting = fits ? "all devices are busy" : job.estimates.first?.reason
                job.waitingReason = fits ? Reason(code: "busy") : job.estimates.first?.reasonCode
            }
            return job
        }
    }

    /// The devices as the hub lists them: each says what its running jobs use.
    func listedDevices() -> [Device] {
        devices.map { device in
            var device = device
            device.roles = device.name == Self.thisMac ? ["agent", "client", "admin"] : ["agent"]
            for id in device.running {
                guard let job = jobs.first(where: { $0.id == id }) else { continue }
                device.load.jobs[id] = JobUsage(
                    cpus: job.spec.cpus * device.load.cpuPercent / 100,
                    memory: ByteCount(job.spec.memory.bytes * 2 / 5),
                    cpuLimit: job.spec.cpus, memoryLimit: job.spec.memory)
            }
            return device
        }
    }

    /// How fast each device runs the demo jobs, compared with this Mac.
    static let speed: [String: Double] = [thisMac: 1, pc: 1.6, vps: 0.45, laptop: 1.2]

    private func estimate(_ job: Job, run: TimeInterval, on device: Device) -> DeviceEstimate {
        if job.spec.gpu && !device.limits.gpu { return DeviceEstimate(device: device.name, reason: "no GPU", reasonCode: Reason(code: "no_gpu")) }
        if let bound = job.placement?.device, bound != device.name {
            return DeviceEstimate(device: device.name, reason: "pinned to another device", reasonCode: Reason(code: "pinned_elsewhere"))
        }
        let canForce = job.state == .queued && device.online
        if let blocked = device.blocked {
            return DeviceEstimate(device: device.name, reason: blocked, reasonCode: device.blockedReason, canForce: canForce)
        }
        if device.paused.isPaused {
            return DeviceEstimate(device: device.name, reason: "paused", reasonCode: Reason(code: "paused"), canForce: canForce)
        }
        let time = run / Self.speed[device.name, default: 1] + 15
        var estimate = DeviceEstimate(device: device.name, eligible: true, finish: time, run: run / Self.speed[device.name, default: 1])
        if !device.online {
            estimate.wake = 90
            estimate.finish = time + 90
        } else if device.running.filter({ $0 != job.id }).count >= device.limits.maxJobs {
            estimate.busy = true
            estimate.canForce = canForce
            estimate.wait = 240
            estimate.finish = time + 240
        }
        return estimate
    }

    mutating func add(_ job: Job, duration: TimeInterval) {
        jobs.append(job)
        durations[job.id] = duration
        if job.state.isActive, let device = job.device, let d = index(of: device) {
            devices[d].running.append(job.id)
        }
    }

    mutating func job(
        _ name: String, project: String, kind: String, timeout: TimeInterval, state: JobState,
        created: Date, started: Date? = nil, finished: Date? = nil, on device: String? = nil, gpu: Bool = false
    ) -> Job {
        var job = Job(
            id: newID(),
            spec: .init(project: project, name: name, kind: kind, toolbox: kind == "video" ? "video" : "node",
                        timeout: timeout, cpus: 4, memory: ByteCount(6 << 30), gpu: gpu),
            state: state,
            device: device,
            attempt: 1,
            submittedBy: Self.thisMac,
            exitCode: state == .succeeded ? 0 : state == .failed ? 1 : nil,
            created: created,
            started: started,
            finished: finished
        )
        if let started, let finished { job.runTime = finished.timeIntervalSince(started) }
        return job
    }

    /// Job IDs look like the hub's: "j-" and ten base32 characters.
    private mutating func newID() -> String {
        let alphabet = Array("abcdefghijklmnopqrstuvwxyz234567")
        return "j-" + String((0..<10).map { _ in alphabet[Int.random(in: 0..<32, using: &rng)] })
    }
}

/// A tiny seedable random number generator, so the simulation can be replayed in tests.
struct SplitMix64: RandomNumberGenerator {
    private var state: UInt64

    init(seed: UInt64) { state = seed }

    mutating func next() -> UInt64 {
        state &+= 0x9E37_79B9_7F4A_7C15
        var z = state
        z = (z ^ (z >> 30)) &* 0xBF58_476D_1CE4_E5B9
        z = (z ^ (z >> 27)) &* 0x94D0_49BB_1331_11EB
        return z ^ (z >> 31)
    }
}
