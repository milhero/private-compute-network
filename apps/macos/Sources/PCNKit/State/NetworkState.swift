import Foundation

/// What the app knows of the network at one moment, and what follows from it. The pages are built
/// from this value, so they can be tested without a running model.
public struct NetworkState: Sendable, Equatable {
    public var connection: ConnectionState = .starting
    /// What the local agent reports about this Mac; nil until it answered once.
    public var thisMac: LocalStatus?
    public var devices: [Device] = []
    public var jobs: [Job] = []
    /// When devices and jobs were last fetched from the hub.
    public var lastHubUpdate: Date?
    /// The forwarded hub routes answered with `hub_unreachable` although the last status said otherwise.
    var hubFailed = false

    public var hubReachable: Bool {
        connection == .connected && thisMac?.hubReachable == true && !hubFailed
    }

    public var menuBarState: MenuBarState {
        MenuBarState.derive(
            connection: connection,
            hubReachable: hubReachable,
            thisMac: thisMac,
            runningOnThisMac: hubReachable && !(thisMacDevice?.running.isEmpty ?? true)
        )
    }

    public var thisMacDevice: Device? {
        guard let name = thisMac?.device else { return nil }
        return devices.first { $0.name == name }
    }

    /// This Mac first, then the others by name.
    public var sortedDevices: [Device] {
        let me = thisMac?.device
        return devices.sorted { a, b in
            if (a.name == me) != (b.name == me) { return a.name == me }
            return a.name.localizedStandardCompare(b.name) == .orderedAscending
        }
    }

    /// Jobs occupying a device, longest running first.
    public var runningJobs: [Job] {
        jobs.filter { $0.state.isActive }
            .sorted { ($0.started ?? $0.created ?? .distantFuture) < ($1.started ?? $1.created ?? .distantFuture) }
    }

    /// Waiting jobs, next in line first: those a person put first, then the oldest.
    public var queuedJobs: [Job] {
        jobs.filter { $0.state == .queued }.sorted { a, b in
            let (first, second) = (a.placement?.first == true, b.placement?.first == true)
            if first != second { return first }
            return (a.created ?? .distantFuture) < (b.created ?? .distantFuture)
        }
    }

    public func job(id: String) -> Job? {
        jobs.first { $0.id == id }
    }
}
