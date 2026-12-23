import Foundation

/// How a device is shown in the sidebar.
public enum DeviceShow: Sendable, Hashable {
    case ready, computing, paused, blocked, offline
    /// Known to the hub but never online: greyed out, "not set up yet".
    case notSetUp
}

/// A device in the sidebar: its state, the load of its busiest part now, and the CPU load of each of the last 60 minutes
/// (oldest first; nil where no heartbeat came).
public struct SidebarDevice: Sendable, Hashable, Identifiable {
    public var device: Device
    public var state: DeviceShow
    public var load: Double?
    public var curve: [Double?]
    public var isThisDevice: Bool

    public var id: String { device.name }
}

public struct SidebarModel: Sendable, Hashable {
    public var devices: [SidebarDevice]
    /// Jobs that wait for a device, for the badge on "Jobs".
    public var waiting: Int
}

public enum Sidebar {
    public static let curveMinutes = 60

    public static func build(devices: [Device], jobs: [Job], thisDevice: String?, load: LoadHistory, now: Date) -> SidebarModel {
        let shown = devices.filter(\.runsJobs).map { d in
            let state = show(d)
            let live = state != .offline && state != .notSetUp
            return SidebarDevice(
                device: d, state: state, load: live ? d.load.busiest.percent : nil,
                curve: state == .notSetUp ? Array(repeating: nil, count: curveMinutes) : curve(load.devices[d.name] ?? [], now: now),
                isThisDevice: d.name == thisDevice)
        }
        func rank(_ d: SidebarDevice) -> Int {
            d.isThisDevice ? 0 : d.state == .notSetUp ? 3 : d.state == .offline ? 2 : 1
        }
        let sorted = shown.sorted {
            rank($0) != rank($1) ? rank($0) < rank($1)
                : $0.device.name.localizedCaseInsensitiveCompare($1.device.name) == .orderedAscending
        }
        return SidebarModel(devices: sorted, waiting: jobs.filter { $0.state == .queued }.count)
    }

    public static func show(_ d: Device) -> DeviceShow {
        if !d.online && d.lastSeen == nil { return .notSetUp }
        switch DeviceActivity(d) {
        case .offline: return .offline
        case .computing: return .computing
        case .paused: return .paused
        case .blocked: return .blocked
        case .idle: return .ready
        }
    }

    private static func curve(_ points: [LoadPoint], now: Date) -> [Double?] {
        var curve = [Double?](repeating: nil, count: curveMinutes)
        let start = now.addingTimeInterval(-TimeInterval(curveMinutes * 60))
        for p in points {
            let i = Int((p.at.timeIntervalSince(start) / 60).rounded(.down))
            if curve.indices.contains(i) { curve[i] = min(max(p.cpuPercent, 0), 100) }
        }
        return curve
    }
}
