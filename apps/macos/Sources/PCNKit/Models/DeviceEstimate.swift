import Foundation

/// When a job that has not finished would be done on one device, as if it started there now.
/// Mirrors `api.DeviceEstimate`; the hub sends one per device with every open job, best first.
public struct DeviceEstimate: Sendable, Hashable {
    public var device: String
    /// The device can run the job; otherwise `reason` says why not ("too few CPUs").
    public var eligible: Bool = false
    public var reason: String?
    /// The device fits the job but runs other jobs first.
    public var busy: Bool = false
    /// Seconds until the device has room, when it is busy.
    public var wait: TimeInterval?
    /// Seconds until a sleeping device is up.
    public var wake: TimeInterval?
    /// Seconds until the job would be done there, waiting and transfers included.
    public var finish: TimeInterval?
    /// `reason` as a code the app translates; nil from older hubs.
    public var reasonCode: Reason?
    /// The device would not start the waiting job now, but does when a person says so.
    public var canForce: Bool = false
    /// What the run time is based on, e.g. "median of 5 runs".
    public var basis: String?
    public var basisCode: Reason?
    /// Seconds the job itself would run there, without waiting or waking.
    public var run: TimeInterval?
    /// Seconds it takes there as a rule, when nothing else goes on; nil from older hubs.
    public var usual: TimeInterval?
    /// What makes it take longer or shorter now.
    public var factors: [RunFactor] = []
    /// The cores the job would get when the device has fewer than it asks for; else 0.
    public var cpus: Double = 0
    /// The same for its memory.
    public var memory: ByteCount = .zero
}

/// One thing that makes a run take longer than usual, or shorter. Mirrors `api.RunFactor`.
public struct RunFactor: Sendable, Hashable {
    public var code: String
    public var args: [String: String] = [:]
    /// The seconds it adds; negative when the job is done sooner because of it.
    public var extra: TimeInterval
}

extension DeviceEstimate: Decodable {
    private enum Keys: String, CodingKey {
        case device, eligible, reason, busy, wait, wake, finish, basis, run, usual, factors, cpus, memory
        case reasonCode = "reason_code", basisCode = "basis_code", canForce = "can_force"
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: Keys.self)
        // An estimate without a device says nothing; the list drops it.
        device = try c.decode(String.self, forKey: .device)
        eligible = c.value(.eligible, or: false)
        reason = c.nonEmptyString(.reason)
        busy = c.value(.busy, or: false)
        wait = c.nonEmptyString(.wait).flatMap(GoDuration.parse)
        wake = c.nonEmptyString(.wake).flatMap(GoDuration.parse)
        finish = c.nonEmptyString(.finish).flatMap(GoDuration.parse)
        reasonCode = c.optional(.reasonCode)
        canForce = c.value(.canForce, or: false)
        basis = c.nonEmptyString(.basis)
        basisCode = c.optional(.basisCode)
        run = c.nonEmptyString(.run).flatMap(GoDuration.parse)
        usual = c.nonEmptyString(.usual).flatMap(GoDuration.parse).flatMap { $0 > 0 ? $0 : nil }
        factors = c.lossyList(.factors)
        cpus = c.value(.cpus, or: 0)
        memory = c.value(.memory, or: .zero)
    }
}

extension RunFactor: Decodable {
    private enum Keys: String, CodingKey { case extra }

    public init(from decoder: any Decoder) throws {
        // A factor is a reason with a time. Without either it says nothing; the list drops it.
        let reason = try Reason(from: decoder)
        let c = try decoder.container(keyedBy: Keys.self)
        guard let extra = c.nonEmptyString(.extra).flatMap(GoDuration.parse) else {
            throw DecodingError.dataCorruptedError(forKey: .extra, in: c, debugDescription: "A factor needs a time")
        }
        self.init(code: reason.code, args: reason.args, extra: extra)
    }
}
