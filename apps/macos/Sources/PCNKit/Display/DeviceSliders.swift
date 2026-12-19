import Foundation

/// The ranges and positions of the device limit sliders, in whole cores and gigabytes, matching
/// the bounds the agent checks: 1 core up to all of them, 1 GB up to the memory the agent sees
/// minus 2 GB, and a cache of at least 2 GB.
public enum DeviceSliders {
    public static let gib: Int64 = 1 << 30
    private static let memoryHeadroomGiB: Int64 = 2
    private static let minimumCacheGiB = 2

    public static func cpus(_ s: LocalSettings) -> ClosedRange<Int> { 1...max(1, s.hardware.cpus) }

    /// A limit of 0 means none: all cores.
    public static func cpuValue(_ s: LocalSettings) -> Int {
        let range = cpus(s)
        return s.limits.cpus <= 0 ? range.upperBound : clamp(Int(s.limits.cpus.rounded(.toNearestOrAwayFromZero)), range)
    }

    public static func memoryGiB(_ s: LocalSettings) -> ClosedRange<Int> {
        1...Int(max(1, s.hardware.memory.bytes / gib - memoryHeadroomGiB))
    }

    /// A limit of 0 means none: as much as the agent allows.
    public static func memoryValue(_ s: LocalSettings) -> Int {
        let range = memoryGiB(s)
        return s.limits.memory.bytes <= 0 ? range.upperBound : clamp(Int((Double(s.limits.memory.bytes) / Double(gib)).rounded()), range)
    }

    /// Up to what the cache and the free disk space hold together, and never below the current limit.
    public static func cacheGiB(_ s: LocalSettings) -> ClosedRange<Int> {
        let room = (s.hardware.diskFree.bytes + s.hardware.cacheUsed.bytes) / gib
        let current = Int64((Double(s.cacheLimit.bytes) / Double(gib)).rounded(.up))
        return minimumCacheGiB...max(minimumCacheGiB, Int(max(room, current)))
    }

    public static func cacheValue(_ s: LocalSettings) -> Int {
        clamp(Int((Double(s.cacheLimit.bytes) / Double(gib)).rounded()), cacheGiB(s))
    }

    public static func bytes(_ gigabytes: Int) -> ByteCount { ByteCount(Int64(gigabytes) * gib) }

    private static func clamp(_ value: Int, _ range: ClosedRange<Int>) -> Int {
        min(max(value, range.lowerBound), range.upperBound)
    }
}
