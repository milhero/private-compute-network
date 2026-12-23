import Foundation

/// How far back a device's curves go.
public enum DeviceSpan: Sendable, Hashable, CaseIterable {
    case hour, day, week

    var hours: Int {
        switch self {
        case .hour: 1
        case .day: 24
        case .week: 24 * 7
        }
    }

    var grid: (step: TimeInterval, count: Int) {
        switch self {
        case .hour: (60, 60)
        case .day: (600, 144)
        case .week: (3600, 168)
        }
    }
}

/// One curve: a value by name with its mean in each step; nil where nothing was measured.
public struct Curve: Sendable, Hashable, Identifiable {
    public var sensor: String
    public var points: [Double?]

    public var id: String { sensor }
}

/// The curves of a device in steps of the same length. Everything in `load` is in percent of what
/// the device has, `heat` is in degrees.
public struct DeviceCurves: Sendable, Hashable {
    public var span: DeviceSpan
    public var start: Date
    public var step: TimeInterval
    public var count: Int
    public var load: [Curve]
    public var heat: [Curve]
    public var ticks: [Date]

    public var end: Date { start.addingTimeInterval(step * Double(count)) }
    public func time(_ index: Int) -> Date { start.addingTimeInterval(step * Double(index)) }
}

/// What the page of one device works out from the hub's measurements.
public enum DevicePage {
    /// The used share of the memory, worked out from what is free.
    public static let memory = "memory"
    /// What the curves need from the hub.
    public static let values = ["cpu_percent", "gpu_percent", "mem_free", "host_mem_free", "cpu_temp", "gpu_temp"]

    public static func curves(_ measured: DeviceMeasurements, device: Device, span: DeviceSpan, now: Date, zone: TimeZone) -> DeviceCurves {
        let (step, count) = span.grid
        // The current step is the last one.
        let end = Date(timeIntervalSince1970: (now.timeIntervalSince1970 / step).rounded(.down) * step + step)
        let start = end.addingTimeInterval(-step * Double(count))
        func line(_ name: String, _ sensor: String, _ change: (Double) -> Double = { $0 }) -> Curve? {
            var sums = [Double](repeating: 0, count: count)
            var samples = [Int](repeating: 0, count: count)
            for point in measured.points {
                let i = Int((point.at.timeIntervalSince(start) / step).rounded(.down))
                guard sums.indices.contains(i), let value = point.values[sensor] else { continue }
                sums[i] += value.mean * Double(value.samples)
                samples[i] += value.samples
            }
            guard samples.contains(where: { $0 > 0 }) else { return nil }
            return Curve(sensor: name, points: sums.indices.map { samples[$0] == 0 ? nil : change(sums[$0] / Double(samples[$0])) })
        }
        let total = Double(device.load.memory.total.bytes)
        let used = total <= 0 ? nil : line(memory, device.load.hostMemTotal > .zero ? "host_mem_free" : "mem_free") {
            min(max(100 * (1 - $0 / total), 0), 100)
        }
        return DeviceCurves(
            span: span, start: start, step: step, count: count,
            load: [line("cpu_percent", "cpu_percent"), line("gpu_percent", "gpu_percent"), used].compactMap(\.self),
            heat: [line("cpu_temp", "cpu_temp"), line("gpu_temp", "gpu_temp")].compactMap(\.self),
            ticks: ticks(span, from: start, to: end, zone: zone))
    }

    /// Every ten minutes, every third hour, or noon in the middle of each day, as clocks on the wall show it.
    private static func ticks(_ span: DeviceSpan, from start: Date, to end: Date, zone: TimeZone) -> [Date] {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = zone
        // Ten minutes divide the offset of every zone in use, but not a start in the middle of them.
        let step: TimeInterval = span == .hour ? 60 : 600
        return stride(from: start, through: end, by: step).filter { time in
            let wall = calendar.dateComponents([.hour, .minute], from: time)
            guard let hour = wall.hour, let minute = wall.minute else { return false }
            switch span {
            case .hour: return minute % 10 == 0
            case .day: return minute == 0 && hour % 3 == 0
            case .week: return minute == 0 && hour == 12
            }
        }
    }
}
