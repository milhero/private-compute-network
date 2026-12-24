import Foundation

/// What giving a waiting job to a device would do.
public enum AssignKind: Sendable, Hashable {
    /// It starts at once.
    case free
    /// It starts once the device has room.
    case busy
    /// The hub wakes the device, then it starts.
    case asleep
    /// The device takes no jobs at the moment: paused, in use or off.
    case blocked
    /// The device can never run it.
    case impossible
}

public struct AssignOption: Sendable, Hashable, Identifiable {
    public var device: String
    public var kind: AssignKind
    public var estimate: DeviceEstimate?
    /// How much later than on the best device the job would be done; nil when it is not worth a word.
    public var later: TimeInterval?

    public var id: String { device }

    /// The job can start there although the device takes no other jobs now.
    public var canForce: Bool { estimate?.canForce == true && (kind == .busy || kind == .blocked) }
}

/// The devices a waiting job can be given to, and what the hub would do with it by itself.
public struct AssignModel: Sendable, Hashable {
    /// The device the hub's forecast has in front; nil when none can take the job now.
    public var best: DeviceEstimate?
    public var options: [AssignOption]
}

public enum Assignment {
    private static let worthAWord: TimeInterval = 60

    public static func build(_ job: Job, _ state: NetworkState) -> AssignModel {
        let best = Now.best(job)
        let devices = state.sortedDevices.filter { $0.runsJobs && ($0.online || $0.lastSeen != nil) }
        return AssignModel(best: best, options: devices.map { device in
            let estimate = job.estimates.first { $0.device == device.name }
            var later: TimeInterval?
            if let estimate, estimate.eligible, estimate.device != best?.device, let finish = estimate.finish, let first = best?.finish {
                later = finish - first >= worthAWord ? finish - first : nil
            }
            return AssignOption(device: device.name, kind: kind(device, estimate), estimate: estimate, later: later)
        })
    }

    private static func kind(_ device: Device, _ estimate: DeviceEstimate?) -> AssignKind {
        // Bound to another device, the job has no forecast here; what the device does now tells enough.
        guard let estimate, estimate.reasonCode?.code != "pinned_elsewhere" else {
            return switch Sidebar.show(device) {
            case .ready: .free
            case .computing: device.running.count >= device.limits.maxJobs ? .busy : .free
            case .paused, .blocked, .offline, .notSetUp: .blocked
            }
        }
        if Now.isImpossible(estimate) { return .impossible }
        if !estimate.eligible { return .blocked }
        return estimate.wake != nil ? .asleep : estimate.busy ? .busy : .free
    }
}
