import Foundation

/// Succeeded out of counted jobs (succeeded and failed; cancelled ones do not count).
public struct SuccessFigure: Sendable, Hashable {
    public var succeeded: Int
    public var counted: Int
    public var failed: Int
}

public struct DeviceTime: Sendable, Hashable {
    public var device: String
    public var time: TimeInterval
}

/// Compute time over time, one bar per hour, day, week or month.
public struct ComputeChart: Sendable, Hashable {
    public var bars: [ChartBar] = []
    public var max: TimeInterval = 0
}

public struct ChartBar: Sendable, Hashable {
    public var start: Date
    public var devices: [DeviceTime]
    public var isCurrent: Bool

    public var total: TimeInterval { devices.reduce(0) { $0 + $1.time } }

    /// One bar per bucket of the hub's answer, the empty ones too.
    static func of(_ buckets: [StatsSlice], to: Date?, bucket: StatsBucket, now: Date) -> [ChartBar] {
        buckets.indices.map { index in
            let start = buckets[index].start
            let end = index + 1 < buckets.count ? buckets[index + 1].start
                : to ?? start.addingTimeInterval(bucket == .hour ? 3600 : 86_400)
            return ChartBar(
                start: start,
                devices: buckets[index].rows.filter { $0.compute > 0 }.map { DeviceTime(device: $0.key, time: $0.compute) },
                isCurrent: start <= now && now < end)
        }
    }
}
