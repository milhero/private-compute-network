import Foundation
import Testing
@testable import PCNKit

@Suite("What a job says about the devices")
struct JobOutlookTests {
    let start = Date(timeIntervalSince1970: 1_800_000_000)
    let estimates = [
        DeviceEstimate(device: "pc", eligible: true, busy: true, wait: 540, finish: 1080),
        DeviceEstimate(device: "mac", eligible: true, wake: 60, finish: 1500),
        DeviceEstimate(device: "vps", reason: "too few CPUs"),
    ]

    @Test func queuedJobListsEveryDevice() throws {
        let outlook = try #require(Job(id: "a", state: .queued, estimates: estimates).outlook)
        #expect(!outlook.elsewhere)
        #expect(outlook.options.map(\.device) == ["pc", "mac"])
        #expect(outlook.unavailable.map(\.device) == ["vps"])
    }

    @Test func runningJobListsTheOtherDevices() throws {
        let outlook = try #require(Job(id: "a", state: .running, device: "pc", estimates: estimates).outlook)
        #expect(outlook.elsewhere)
        #expect(outlook.options.map(\.device) == ["mac"])
        #expect(outlook.unavailable.map(\.device) == ["vps"])
    }

    @Test func nothingToSay() {
        #expect(Job(id: "a", state: .succeeded, estimates: estimates).outlook == nil)
        #expect(Job(id: "a", state: .queued).outlook == nil)
        #expect(Job(id: "a", state: .running, device: "pc", estimates: [estimates[0]]).outlook == nil)
    }

    @Test func timeLeft() {
        let job = Job(id: "a", state: .running, started: start, forecast: 600)
        #expect(job.remaining(at: start + 240) == 360)
        #expect(job.remaining(at: start + 700) == nil && job.pastForecast(at: start + 700))
        #expect(Job(id: "a", state: .running, started: start).remaining(at: start + 10) == nil)
        #expect(Job(id: "a", state: .queued, forecast: 600).remaining(at: start) == nil)
    }
}
