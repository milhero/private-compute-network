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
}

extension DeviceEstimate: Decodable {
    private enum Keys: String, CodingKey {
        case device, eligible, reason, busy, wait, wake, finish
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
    }
}
