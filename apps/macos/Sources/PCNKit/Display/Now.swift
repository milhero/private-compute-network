import Foundation

/// The one thing the page "Now" says first.
public enum Situation: Sendable, Hashable {
    case fine
    /// A job failed and nobody has settled it yet.
    case failed
    /// A waiting job fits no device at all.
    case stuck
}

/// What the network does at the moment: what went wrong, each device, and what waits.
public struct NowModel: Sendable, Hashable {
    public var running: Int
    public var waiting: Int
    /// Jobs that succeeded since midnight; nil when not all of today's jobs are known.
    public var doneToday: Int?
    /// Failed jobs that are still open, newest first.
    public var failures: [Job]
    /// This Mac first, then the others by name. Devices that were never online are left out.
    public var devices: [NowDevice]
    /// Waiting jobs in the order the hub takes them.
    public var queue: [QueuedJob]

    public var stuck: Int { queue.count(where: \.stuck) }

    public var situation: Situation {
        !failures.isEmpty ? .failed : stuck > 0 ? .stuck : .fine
    }
}

public struct NowDevice: Sendable, Hashable, Identifiable {
    public var device: Device
    public var state: DeviceShow
    public var isThisDevice: Bool
    public var jobs: [RunningJob]

    public var id: String { device.name }
}

public struct RunningJob: Sendable, Hashable, Identifiable {
    public var job: Job
    /// 0 to 1 of the forecast; nil without one.
    public var progress: Double?
    public var remaining: TimeInterval?
    public var overrun: Bool = false

    public var id: String { job.id }
}

public struct QueuedJob: Sendable, Hashable, Identifiable {
    public var job: Job
    /// Its place in the queue, from 1.
    public var number: Int
    /// When it would be done if nothing before it took a device away; nil when nobody can tell.
    public var finish: Date?
    /// No device of the network fits it, whatever it waits for.
    public var stuck: Bool

    public var id: String { job.id }
}

public enum Now {
    /// How long a failed job stays on the page when nobody settles it.
    public static let failuresFor: TimeInterval = 24 * 3600

    /// Reasons that no amount of waiting changes.
    private static let lasting: Set<String> = [
        "wrong_project", "avoided", "arch", "vps_only", "away_from_home", "not_isolated", "no_gpu", "agent_outdated",
        "too_few_cpus", "too_little_memory", "no_toolbox", "no_device",
    ]

    /// `earlier` holds finished jobs from the hub's history, at least those since midnight; the live
    /// ones win over them. `complete` says whether these are all of today's jobs, `settled` names
    /// the failed jobs the user is done with.
    public static func build(_ state: NetworkState, earlier: [Job], complete: Bool, settled: [String], now: Date,
                             zone: TimeZone) -> NowModel {
        let jobs = merged(earlier, state.jobs)
        let midnight = Zones.day(now, zone: zone).start
        let running = state.runningJobs
        let queued = state.queuedJobs
        let fetched = state.lastHubUpdate ?? now
        let devices = state.sortedDevices.filter(\.runsJobs).map { device in
            NowDevice(device: device, state: Sidebar.show(device), isThisDevice: device.name == state.thisMac?.device,
                      jobs: running.filter { $0.device == device.name }.map { progress($0, now: now) })
        }
        return NowModel(
            running: running.count,
            waiting: queued.count,
            doneToday: complete ? jobs.count { $0.state == .succeeded && ($0.finished ?? .distantPast) >= midnight } : nil,
            failures: failures(jobs, settled: settled, now: now),
            devices: devices.filter { $0.state != .notSetUp },
            queue: queued.enumerated().map { index, job in
                QueuedJob(job: job, number: index + 1, finish: best(job)?.finish.map(fetched.addingTimeInterval), stuck: isStuck(job))
            })
    }

    /// Two lists as one; a job in both is taken from the second, the newer one.
    public static func merged(_ earlier: [Job], _ live: [Job]) -> [Job] {
        var place: [String: Int] = [:]
        var all: [Job] = []
        for job in earlier + live {
            if let index = place[job.id] {
                all[index] = job
            } else {
                place[job.id] = all.count
                all.append(job)
            }
        }
        return all
    }

    /// Of each job the last run, if it failed within a day and nobody settled it. A run that came
    /// after it and passed, or is under way, settles it too.
    private static func failures(_ jobs: [Job], settled: [String], now: Date) -> [Job] {
        struct Name: Hashable {
            let project: String
            let title: String
        }
        let runs = Dictionary(grouping: jobs.filter { $0.state != .cancelled }) {
            Name(project: $0.spec.project, title: Texts.jobTitle($0))
        }
        return runs.values
            .compactMap { $0.max { ($0.created ?? .distantPast) < ($1.created ?? .distantPast) } }
            .filter { job in
                guard job.state.isFailure, let finished = job.finished else { return false }
                return now.timeIntervalSince(finished) < failuresFor && !settled.contains(job.id)
            }
            .sorted { ($0.finished ?? .distantPast) > ($1.finished ?? .distantPast) }
    }

    public static func progress(_ job: Job, now: Date) -> RunningJob {
        if let elapsed = job.elapsed(at: now), let left = job.remaining(at: now) {
            return RunningJob(job: job, progress: elapsed / (elapsed + left), remaining: left)
        }
        let overrun = job.pastForecast(at: now)
        return RunningJob(job: job, progress: overrun ? 1 : nil, overrun: overrun)
    }

    /// The device that would be done with the job first; nil when none can take it now.
    public static func best(_ job: Job) -> DeviceEstimate? {
        job.estimates.filter { $0.eligible && $0.finish != nil }.min { ($0.finish ?? 0) < ($1.finish ?? 0) }
    }

    /// Every device is ruled out for a reason that stays.
    public static func isStuck(_ job: Job) -> Bool {
        if job.waitingReason?.code == "no_device" { return true }
        // A person who bound the job to one device can free it again; only that device counts meanwhile.
        let bound = job.placement?.device
        let left = job.estimates.filter { bound == nil || $0.device == bound }
        return !left.isEmpty && left.allSatisfy(isImpossible)
    }

    /// The device can never run the job as both are now.
    public static func isImpossible(_ estimate: DeviceEstimate) -> Bool {
        guard !estimate.eligible, !estimate.canForce, let reason = estimate.reasonCode else { return false }
        return lasting.contains(reason.code)
    }
}
