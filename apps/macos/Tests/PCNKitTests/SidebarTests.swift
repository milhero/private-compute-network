import Foundation
import Testing
@testable import PCNKit

@Suite("The sidebar")
struct SidebarTests {
    @Test func aDeviceNeverOnlineIsNotSetUp() throws {
        let s = Sidebar.build(devices: [Make.device("pc", color: "purple"), Make.device("mac", color: "teal", online: false, seen: false)],
                              jobs: [], thisDevice: "pc", load: .empty, now: Make.now)
        let mac = try #require(s.devices.first { $0.device.name == "mac" })
        #expect(mac.state == .notSetUp)
        #expect(mac.load == nil)
        #expect(mac.curve.count == Sidebar.curveMinutes)
        #expect(mac.curve.allSatisfy { $0 == nil })
        #expect(s.devices.last?.device.name == "mac")
    }

    @Test func thisDeviceComesFirstAndCurvesKeepGaps() throws {
        let load = LoadHistory(minutes: 60, devices: ["pc": [
            LoadPoint(at: Make.now.addingTimeInterval(-180), cpuPercent: 40),
            LoadPoint(at: Make.now.addingTimeInterval(-60), cpuPercent: 56),
        ]])
        let s = Sidebar.build(devices: [Make.device("alpha", color: "blue"), Make.device("pc", color: "purple", cpu: 56)],
                              jobs: [], thisDevice: "pc", load: load, now: Make.now)
        #expect(s.devices.map(\.device.name) == ["pc", "alpha"])
        let pc = s.devices[0]
        #expect(pc.isThisDevice)
        #expect(pc.load == 56)
        #expect(pc.curve.count == 60)
        #expect(Array(pc.curve[57...59]) == [40, nil, 56])
        #expect(pc.curve[0] == nil)
    }

    @Test func offlineDevicesComeAfterTheOnesOnline() {
        let s = Sidebar.build(devices: [Make.device("b-off", online: false), Make.device("a-on"), Make.device("c-on")],
                              jobs: [], thisDevice: nil, load: .empty, now: Make.now)
        #expect(s.devices.map(\.device.name) == ["a-on", "c-on", "b-off"])
        #expect(s.devices.last?.state == .offline)
        #expect(s.devices.last?.load == nil)
    }

    @Test func identitiesThatRunNoJobsAreLeftOut() {
        var cli = Make.device("laptop-cli")
        cli.roles = ["client"]
        let s = Sidebar.build(devices: [Make.device("pc"), cli], jobs: [], thisDevice: "pc", load: .empty, now: Make.now)
        #expect(s.devices.map(\.device.name) == ["pc"])
    }

    @Test func theBadgeCountsWaitingJobs() {
        let jobs = [Make.job("q1", .queued), Make.job("q2", .queued), Make.job("r", .running, device: "pc", started: -1)]
        #expect(Sidebar.build(devices: [Make.device("pc")], jobs: jobs, thisDevice: "pc", load: .empty, now: Make.now).waiting == 2)
    }
}
