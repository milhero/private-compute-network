import Foundation
import Observation
import os

/// The app's view of the network. It polls the local agent every few seconds,
/// listens to the live event stream in parallel, and turns every failure into
/// a state the window can show instead of an error message.
@MainActor
@Observable
public final class NetworkModel {
    // MARK: State shown by the UI

    public private(set) var connection: ConnectionState = .starting
    /// What the local agent reports about this Mac; nil until it answered once.
    public private(set) var thisMac: LocalStatus?
    public private(set) var devices: [Device] = []
    /// All known jobs, newest first.
    public private(set) var jobs: [Job] = []
    /// When devices and jobs were last fetched from the hub.
    public private(set) var lastHubUpdate: Date?
    /// True while the live event stream is connected.
    public private(set) var isLive = false
    public private(set) var pauseRequest: ActionState = .idle
    public private(set) var wakeRequest: ActionState = .idle
    public private(set) var runtimeStartRequest: ActionState = .idle
    /// The agent does not offer the wake route (it arrives with a later stage).
    public private(set) var wakeUnavailable = false

    public enum ActionState: Sendable, Equatable {
        case idle
        case sending
        case done(Date)
        case failed
    }

    /// Called once for every job that finished or failed while the app was running.
    @ObservationIgnored public var onJobFinished: (@MainActor (Job) -> Void)?

    // MARK: Derived state

    /// The forwarded hub routes answered with `hub_unreachable` although the last status said otherwise.
    private var hubFailedSinceStatus = false

    /// Everything above as one value, which the pages are built from.
    public var state: NetworkState {
        NetworkState(connection: connection, thisMac: thisMac, devices: devices, jobs: jobs,
                     lastHubUpdate: lastHubUpdate, hubFailed: hubFailedSinceStatus)
    }

    public var hubReachable: Bool { state.hubReachable }
    public var menuBarState: MenuBarState { state.menuBarState }
    public var thisMacDevice: Device? { state.thisMacDevice }
    public var sortedDevices: [Device] { state.sortedDevices }
    public var runningJobs: [Job] { state.runningJobs }
    public var queuedJobs: [Job] { state.queuedJobs }
    public func job(id: String) -> Job? { state.job(id: id) }

    /// Devices that "Wake PC" can target: those the hub knows how to wake, except this Mac.
    public var wakeCandidates: [Device] {
        sortedDevices.filter { $0.wakeable && $0.name != thisMac?.device }
    }

    /// The device "Wake PC" acts on: the preferred one when it exists, else the first candidate.
    public func wakeTarget(preferred: String?) -> Device? {
        let candidates = wakeCandidates
        return candidates.first { $0.name == preferred } ?? candidates.first
    }

    // MARK: Lifecycle

    private let backend: any Backend
    private let pollInterval: Duration
    private let setup: @Sendable () -> SetupState
    @ObservationIgnored private var tracker: JobOutcomeTracker
    @ObservationIgnored private var tasks: [Task<Void, Never>] = []
    @ObservationIgnored private let log = Logger(subsystem: "pcn.menubar", category: "network")

    public init(backend: any Backend, pollInterval: Duration = .seconds(5), now: Date = .now,
                setup: @escaping @Sendable () -> SetupState = { .unavailable }) {
        self.backend = backend
        self.pollInterval = pollInterval
        self.setup = setup
        self.tracker = JobOutcomeTracker(since: now)
    }

    /// Starts polling and the live stream. Safe to call once at launch.
    public func start() {
        guard tasks.isEmpty else { return }
        tasks.append(Task { [weak self] in await self?.pollLoop() })
        tasks.append(Task { [weak self] in await self?.liveLoop() })
    }

    public func stop() {
        tasks.forEach { $0.cancel() }
        tasks.removeAll()
        isLive = false
    }

    private func pollLoop() async {
        while !Task.isCancelled {
            await refresh()
            try? await Task.sleep(for: pollInterval)
        }
    }

    /// Reconnects with exponential backoff. Only a stream that stayed open for a
    /// while resets the delay, so an agent that accepts and drops at once is not hammered.
    private func liveLoop() async {
        var attempt = 0
        while !Task.isCancelled {
            var openedAt: Date?
            do {
                for try await update in backend.liveUpdates() {
                    switch update {
                    case .opened:
                        isLive = true
                        openedAt = .now
                        // Catch up on anything missed while the stream was down.
                        await refresh()
                    case .event(let event):
                        apply(event)
                    }
                }
            } catch is CancellationError {
                break
            } catch {
                // Expected while the agent or hub is down; the poll loop reports the state.
            }
            isLive = false
            if let openedAt, Date.now.timeIntervalSince(openedAt) > 30 { attempt = 0 }
            let delay = Backoff.delay(attempt: attempt) * Double.random(in: 0.8...1.2)
            attempt += 1
            try? await Task.sleep(for: .seconds(delay))
        }
        isLive = false
    }

    // MARK: Fetching

    /// Fetches status, devices and jobs once.
    public func refresh() async {
        let status: LocalStatus
        do {
            status = try await backend.status()
        } catch {
            setConnection(for: error)
            return
        }
        setConnection(.connected)
        thisMac = status
        hubFailedSinceStatus = false
        // This Mac's own jobs come with the status, so they stay current even without the hub.
        for job in status.running { upsert(job) }

        guard status.hubReachable else { return }
        do {
            async let fetchedDevices = backend.devices()
            async let fetchedJobs = backend.jobs()
            let (newDevices, newJobs) = try await (fetchedDevices, fetchedJobs)
            devices = newDevices.filter(\.runsJobs)
            replaceJobs(with: newJobs, keeping: status.running)
            lastHubUpdate = .now
        } catch BackendError.hubUnreachable {
            hubFailedSinceStatus = true
        } catch {
            // Keep the last known lists; the next poll tries again.
            log.debug("hub lists failed: \(String(describing: error), privacy: .public)")
        }
    }

    private func setConnection(for error: any Error) {
        switch error as? BackendError {
        case .notConfigured: setConnection(.notConfigured(setup()))
        case .agentUnreachable: setConnection(.agentUnreachable)
        case .unauthorized: setConnection(.unauthorized)
        case .hubUnreachable, .unavailable, .server, .invalidResponse, .refused, .busy, .notPossible: setConnection(.agentError)
        case nil: if !(error is CancellationError) { setConnection(.agentError) }
        }
    }

    private func setConnection(_ new: ConnectionState) {
        guard new != connection else { return }
        log.info("connection: \(String(describing: new), privacy: .public)")
        connection = new
    }

    // MARK: Merging

    func apply(_ event: Event) {
        switch event.kind {
        case .deviceUpdated:
            if let device = event.device { upsert(device) }
        case .jobUpdated:
            if let job = event.job { upsert(job) }
        case .other:
            break
        }
    }

    private func upsert(_ device: Device) {
        guard device.runsJobs else { return }
        if let index = devices.firstIndex(where: { $0.name == device.name }) {
            devices[index] = device
        } else {
            devices.append(device)
        }
    }

    private func upsert(_ job: Job) {
        var job = job
        if let index = jobs.firstIndex(where: { $0.id == job.id }) {
            // Events and the status carry a job without the hub's outlook. Keep the last one
            // until the next list brings a fresh one.
            if !job.state.isTerminal && job.estimates.isEmpty {
                job.estimates = jobs[index].estimates
                if job.state == .queued && job.waiting == nil {
                    job.waiting = jobs[index].waiting
                    job.waitingReason = job.waitingReason ?? jobs[index].waitingReason
                    job.waitingDevice = job.waitingDevice ?? jobs[index].waitingDevice
                }
                // An end belongs to one run: a job that started again has a new one.
                if job.started == jobs[index].started {
                    job.ends = job.ends ?? jobs[index].ends
                    job.endsLate = job.endsLate ?? jobs[index].endsLate
                }
                job.needs = job.needs ?? jobs[index].needs
            }
            jobs[index] = job
        } else {
            jobs.append(job)
            jobs.sort { ($0.created ?? .distantPast) > ($1.created ?? .distantPast) }
        }
        report(job)
    }

    private func replaceJobs(with list: [Job], keeping running: [Job]) {
        var merged = list
        // The status is fresher for this Mac's jobs than the list, which may lag a moment behind.
        for job in running where !merged.contains(where: { $0.id == job.id }) {
            merged.append(job)
        }
        merged.sort { ($0.created ?? .distantPast) > ($1.created ?? .distantPast) }
        jobs = merged
        for job in merged { report(job) }
        tracker.prune(keeping: Set(merged.map(\.id)))
    }

    private func report(_ job: Job) {
        if tracker.observe(job) { onJobFinished?(job) }
    }

    // MARK: Actions

    /// Pauses or resumes this Mac. Shows the new mode right away and reverts if the agent refuses.
    public func setPause(_ mode: PauseMode) async {
        guard let name = thisMac?.device, connection == .connected else { return }
        let previous = thisMac?.paused ?? .off
        thisMac?.paused = mode
        pauseRequest = .sending
        do {
            if let device = try await backend.setPause(device: name, mode: mode) { upsert(device) }
            pauseRequest = .done(.now)
        } catch {
            thisMac?.paused = previous
            pauseRequest = .failed
        }
    }

    /// Pauses or resumes any device of the network (from the window's sidebar). Throws the
    /// agent's or hub's refusal; nothing changes then.
    public func pause(device name: String, mode: PauseMode) async throws {
        guard connection == .connected else { throw BackendError.agentUnreachable }
        if let device = try await backend.setPause(device: name, mode: mode) { upsert(device) }
        if name == thisMac?.device { thisMac?.paused = mode }
    }

    /// Asks the hub to cancel a job, then reads the lists again. Throws the hub's refusal.
    public func cancel(job id: String) async throws {
        try await backend.cancel(job: id)
        await refresh()
    }

    /// Decides by hand where and when a waiting job runs, then reads the lists again. Throws the
    /// hub's refusal.
    public func place(job id: String, _ placement: Placement) async throws {
        try await backend.place(job: id, placement)
        await refresh()
    }

    /// Lets a device compute until a time whatever pauses it meanwhile, or ends that with nil, then
    /// reads the lists again. Throws the hub's refusal.
    public func extend(device name: String, until: Date?) async throws {
        if let until {
            try await backend.extend(device: name, until: until)
        } else {
            try await backend.endExtension(device: name)
        }
        await refresh()
    }

    /// This Mac's container runtime is down, so it takes no jobs.
    public var runtimeDown: Bool { thisMac?.blockedReason?.code == "runtime_down" }

    /// Asks the agent to start the container runtime; needs no hub.
    public func startRuntime() async {
        guard connection == .connected, runtimeStartRequest != .sending else { return }
        runtimeStartRequest = .sending
        do {
            try await backend.startRuntime()
            runtimeStartRequest = .idle
            await refresh()
        } catch {
            runtimeStartRequest = .failed
        }
    }

    /// Asks the hub to wake a device. A missing route marks the feature unavailable for this session.
    public func wake(_ device: String) async {
        guard connection == .connected, !wakeUnavailable else { return }
        wakeRequest = .sending
        do {
            try await backend.wake(device: device)
            wakeRequest = .done(.now)
        } catch BackendError.unavailable {
            wakeUnavailable = true
            wakeRequest = .idle
        } catch {
            wakeRequest = .failed
        }
    }
}
