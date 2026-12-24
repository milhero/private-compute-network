import Foundation
import Testing
@testable import PCNKit

@Suite("The sidebar")
struct SidebarTests {
    private func build(_ devices: [Device], jobs: [Job] = [], this: String? = "pc") -> SidebarModel {
        Sidebar.build(NetworkState(connection: .connected, thisMac: this.map { LocalStatus(device: $0, hubReachable: true) },
                                   devices: devices, jobs: jobs))
    }

    @Test func aDeviceNeverOnlineIsNotSetUpAndComesLast() throws {
        let s = build([Make.device("pc"), Make.device("mac", online: false, seen: false), Make.device("vps")])
        let mac = try #require(s.devices.last)
        #expect(mac.device.name == "mac")
        #expect(mac.state == .notSetUp)
        #expect(mac.load == nil)
    }

    /// A device that goes to sleep or computes stays where it was.
    @Test func everyDeviceKeepsItsPlaceWhateverItDoes() {
        let s = build([Make.device("vps", cpu: 12), Make.device("mac", online: false), Make.device("pc", cpu: 56)])
        #expect(s.devices.map(\.device.name) == ["pc", "mac", "vps"])
        #expect(s.devices.map(\.load) == [56, nil, 12])
        #expect(s.devices.map(\.isThisDevice) == [true, false, false])
        #expect(s.devices.map { Mark($0.state) } == [.waiting, .away, .waiting])
    }

    @Test func identitiesThatRunNoJobsAreLeftOut() {
        var cli = Make.device("laptop-cli")
        cli.roles = ["client"]
        #expect(build([Make.device("pc"), cli]).devices.map(\.device.name) == ["pc"])
    }

    @Test func theBadgeCountsWaitingJobs() {
        let jobs = [Make.job("q1", .queued), Make.job("q2", .queued), Make.job("r", .running, device: "pc", started: -1)]
        #expect(build([Make.device("pc")], jobs: jobs).waiting == 2)
    }
}
