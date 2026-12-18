import Foundation
import Testing
@testable import PCNKit

@Suite("Decoding the wire format")
struct DecodingTests {
    let decoder = JSONDecoder.pcn()

    @Test func device() throws {
        let device = try decoder.decode(Device.self, from: Fixtures.device.data)
        #expect(device.name == "desktop-pc")
        #expect(device.tags == ["home", "gpu"])
        #expect(device.online)
        #expect(device.paused == .afterJob)
        #expect(device.blocked == "gaming")
        #expect(device.limits.maxJobs == 3)
        #expect(device.limits.memory == ByteCount(32 << 30))
        #expect(device.limits.gpu)
        #expect(device.load.cpuPercent == 87.5)
        #expect(device.load.memTotal == ByteCount(34_359_738_368))
        #expect(device.running == ["j-abcdefghij"])
        #expect(device.version == "0.2.0")
        #expect(device.wakeable)
        let lastSeen = try #require(device.lastSeen)
        #expect(abs(lastSeen.timeIntervalSince1970 - 1_797_538_683.123_456_789) < 0.001)
    }

    @Test func jobWithForecastAndEstimates() throws {
        let json = """
        {"id":"j-1","state":"queued","forecast":"9m30s","waiting":"busy","estimates":[
          {"device":"pc","eligible":true,"busy":true,"wait":"9m0s","finish":"18m0s"},
          {"device":"mac","eligible":true,"wake":"1m0s","finish":"25m0s"},
          {"device":"vps","eligible":false,"reason":"too few CPUs"},
          {"eligible":true}
        ]}
        """
        let job = try decoder.decode(Job.self, from: Data(json.utf8))
        #expect(job.forecast == 570)
        #expect(job.waiting == "busy")
        #expect(job.estimates.map(\.device) == ["pc", "mac", "vps"])
        #expect(job.estimates[0].eligible && job.estimates[0].busy)
        #expect(job.estimates[0].wait == 540 && job.estimates[0].finish == 1080)
        #expect(job.estimates[1].wake == 60 && !job.estimates[1].busy)
        #expect(!job.estimates[2].eligible && job.estimates[2].reason == "too few CPUs")
    }

    @Test func jobWithoutForecastOrEstimates() throws {
        let job = try decoder.decode(Job.self, from: Data(#"{"id":"j-2","forecast":"soon","estimates":"x"}"#.utf8))
        #expect(job.forecast == nil)
        #expect(job.waiting == nil)
        #expect(job.estimates.isEmpty)
    }

    @Test func minimalDeviceUsesDefaults() throws {
        let device = try decoder.decode(Device.self, from: Fixtures.minimalDevice.data)
        #expect(device.name == "vps")
        #expect(device.tags.isEmpty)
        #expect(device.paused == .off)
        #expect(device.blocked == nil)
        #expect(device.running.isEmpty)
        #expect(device.lastSeen == nil)
        #expect(!device.isVPS)
        #expect(!device.wakeable)
    }

    @Test func deviceWithoutNameFails() {
        #expect(throws: DecodingError.self) {
            try decoder.decode(Device.self, from: #"{"online": true}"#.data)
        }
    }

    @Test func runningJob() throws {
        let job = try decoder.decode(Job.self, from: Fixtures.runningJob.data)
        #expect(job.id == "j-abcdefghij")
        #expect(job.state == .running)
        #expect(job.state.isActive)
        #expect(job.device == "desktop-pc")
        #expect(job.spec.project == "example")
        #expect(job.spec.name == "api-tests")
        #expect(job.spec.kind == "test")
        #expect(job.spec.timeout == 1800)
        #expect(job.spec.cpus == 4)
        #expect(job.spec.memory == ByteCount(6 << 30))
        #expect(job.commit == "3f2c1ab")
        #expect(job.dirty)
        #expect(job.exitCode == nil)
        #expect(job.finished == nil)
        let created = try #require(job.created)
        let started = try #require(job.started)
        #expect(started.timeIntervalSince(created) == 3.5)
        #expect(job.elapsed(at: started.addingTimeInterval(65)) == 65)
    }

    @Test func failedJob() throws {
        let job = try decoder.decode(Job.self, from: Fixtures.failedJob.data)
        #expect(job.state == .failed)
        #expect(job.state.isTerminal)
        #expect(job.state.isFailure)
        #expect(job.exitCode == 2)
        #expect(job.error == "exit status 2")
        #expect(job.attempt == 2)
        #expect(job.spec.timeout == 3600)
        // The hub also accepts sizes as strings; the app reads both.
        #expect(job.spec.memory == ByteCount(4 << 30))
        #expect(job.elapsed(at: .now) == 240)
    }

    @Test func queuedJob() throws {
        let job = try decoder.decode(Job.self, from: Fixtures.queuedJob.data)
        #expect(job.state == .queued)
        #expect(job.device == nil)
        #expect(job.started == nil)
        #expect(job.spec.gpu)
        #expect(job.elapsed(at: .now) == nil)
    }

    @Test func unknownJobStateIsTolerated() throws {
        let job = try decoder.decode(Job.self, from: #"{"id": "j-1", "state": "hibernating", "spec": {"timeout": "soon"}}"#.data)
        #expect(job.state == .unknown)
        #expect(!job.state.isTerminal)
        #expect(job.spec.timeout == nil)
    }

    @Test func localStatus() throws {
        let status = try decoder.decode(LocalStatus.self, from: Fixtures.localStatus.data)
        #expect(status.device == "macbook-pro")
        #expect(status.agentVersion == "0.2.0")
        #expect(status.hubReachable)
        #expect(status.paused == .off)
        #expect(status.blocked == "on battery")
        #expect(status.power == .battery)
        #expect(status.running.map(\.id) == ["j-abcdefghij"])
        #expect(status.cacheUsed == ByteCount(3_400_000_000))
        #expect(status.cacheLimit == ByteCount(20 << 30))
    }

    @Test func idleLocalStatusWithNullList() throws {
        let status = try decoder.decode(LocalStatus.self, from: Fixtures.idleLocalStatus.data)
        #expect(!status.hubReachable)
        #expect(status.paused == .now)
        #expect(status.blocked == nil)
        #expect(status.power == .unknown)
        #expect(status.running.isEmpty)
    }

    @Test func events() throws {
        let deviceEvent = try decoder.decode(Event.self, from: Fixtures.deviceEvent.data)
        #expect(deviceEvent.kind == .deviceUpdated)
        #expect(deviceEvent.device?.name == "desktop-pc")
        #expect(deviceEvent.job == nil)
        #expect(deviceEvent.at != nil)

        let jobEvent = try decoder.decode(Event.self, from: Fixtures.jobEvent.data)
        #expect(jobEvent.kind == .jobUpdated)
        #expect(jobEvent.job?.id == "j-zyxwvutsrq")

        let future = try decoder.decode(Event.self, from: #"{"type": "hub.restarted", "at": "2026-12-17T21:00:00Z"}"#.data)
        #expect(future.kind == .other("hub.restarted"))
    }

    @Test func apiError() throws {
        let error = try decoder.decode(APIError.self, from: Fixtures.hubUnreachableError.data)
        #expect(error.code == APIError.hubUnreachable)
        #expect(error.message.contains("no route to host"))
    }

    @Test func listsSkipBrokenElements() throws {
        let json = "[\(Fixtures.device), {\"online\": true}, \(Fixtures.minimalDevice)]"
        let list = try decoder.decode(LossyList<Device>.self, from: json.data)
        #expect(list.elements.map(\.name) == ["desktop-pc", "vps"])
    }

    @Test func goZeroTimeMeansNotSet() throws {
        let job = try decoder.decode(Job.self, from: #"{"id": "j-1", "started": "0001-01-01T00:00:00Z"}"#.data)
        #expect(job.started == nil)
    }

    @Test(arguments: [
        ("2026-12-17T21:18:03Z", 1_797_542_283.0),
        ("2026-12-17T21:18:03.5Z", 1_797_542_283.5),
        ("2026-12-17T21:18:03+01:00", 1_797_538_683.0),
        ("2026-12-17T21:18:03.123456789-02:00", 1_797_549_483.123_456_789),
    ])
    func rfc3339(text: String, expected: TimeInterval) throws {
        let date = try #require(RFC3339.parse(text))
        #expect(abs(date.timeIntervalSince1970 - expected) < 0.001)
    }

    @Test(arguments: [
        ("1024", Int64(1024)),
        ("512M", Int64(512 << 20)),
        ("4G", Int64(4 << 30)),
        ("1.5GiB", Int64(1536 << 20)),
        ("2t", Int64(2) << 40),
    ])
    func byteCountStrings(text: String, bytes: Int64) {
        #expect(ByteCount.parse(text) == ByteCount(bytes))
    }

    @Test func invalidByteCount() {
        #expect(ByteCount.parse("") == nil)
        #expect(ByteCount.parse("lots") == nil)
        #expect(ByteCount.parse("-1G") == nil)
    }
}
