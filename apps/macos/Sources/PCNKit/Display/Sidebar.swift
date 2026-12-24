import Foundation

/// How a device is shown.
public enum DeviceShow: Sendable, Hashable {
    case ready, computing, paused, blocked, offline
    /// Known to the hub but never online: greyed out, "not set up yet".
    case notSetUp
}

/// A device in the sidebar: its state and the load of its busiest part, nil while it is away.
public struct SidebarDevice: Sendable, Hashable, Identifiable {
    public var device: Device
    public var state: DeviceShow
    public var load: Double?
    public var isThisDevice: Bool

    public var id: String { device.name }
}

public struct SidebarModel: Sendable, Hashable {
    public var devices: [SidebarDevice]
    /// Jobs that wait for a device.
    public var waiting: Int
}

public enum Sidebar {
    /// This Mac first, then the others by name, whatever they do, so a device keeps its place.
    /// Only those that were never online come last.
    public static func build(_ state: NetworkState) -> SidebarModel {
        let shown = state.sortedDevices.filter(\.runsJobs).map { device in
            let show = show(device)
            let live = show != .offline && show != .notSetUp
            return SidebarDevice(device: device, state: show, load: live ? device.load.busiest.percent : nil,
                                 isThisDevice: device.name == state.thisMac?.device)
        }
        return SidebarModel(devices: shown.filter { $0.state != .notSetUp } + shown.filter { $0.state == .notSetUp },
                            waiting: state.queuedJobs.count)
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
}
