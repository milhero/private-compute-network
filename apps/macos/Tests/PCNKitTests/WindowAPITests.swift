import Foundation
import Testing
@testable import PCNKit

@Suite("Wire types and calls for the window")
struct WindowAPITests {
    let decoder = JSONDecoder.pcn()

    // MARK: Decoding

    @Test func statistics() throws {
        let stats = try decoder.decode(Stats.self, from: try SharedFixture.data("stats.json"))
        #expect(stats.bucket == .day)
        #expect(stats.group == .device)
        #expect(stats.buckets.count == 3)
        #expect(stats.buckets[1].rows.isEmpty)
        #expect(stats.buckets[0].rows.first?.key == "pc")
        #expect(stats.buckets[0].rows.first?.compute == 2400)
        #expect(stats.buckets[0].rows.first?.medianRun == 540)
        #expect(stats.buckets[2].rows.first?.compute == 3723)
        #expect(stats.totals.map(\.key) == ["pc", "vps"])
        #expect(stats.totals[1].failed == 1)
        #expect(stats.saved == SavedTime(baselineTag: "vps", jobs: 5, time: 85 * 60))
        #expect(stats.from == RFC3339.parse("2026-12-14T00:00:00+01:00"))
    }

    @Test func statisticsWithoutBaseline() throws {
        let stats = try decoder.decode(Stats.self, from: #"{"bucket": "hour", "group": "project", "buckets": null, "totals": null}"#.data)
        #expect(stats.bucket == .hour)
        #expect(stats.group == .project)
        #expect(stats.buckets.isEmpty)
        #expect(stats.saved == nil)
    }

    @Test func localSettings() throws {
        let settings = try decoder.decode(LocalSettings.self, from: try SharedFixture.data("local-settings.json"))
        #expect(settings.whileActive == .gentle)
        #expect(settings.modes == [.full, .gentle, .away])
        #expect(settings.limits == LocalLimits(cpus: 10, memory: ByteCount(16 << 30), gpu: true))
        #expect(settings.cacheLimit == ByteCount(40 << 30))
        #expect(settings.hardware.cpus == 12)
        #expect(settings.hardware.memory == ByteCount(24 << 30))
        #expect(settings.hardware.gpu)
        #expect(settings.hardware.diskFree == ByteCount(300_647_710_720))
        #expect(settings.hardware.cacheUsed == ByteCount(13_314_398_617))
    }

    @Test func reasonsAndWake() throws {
        let device = try decoder.decode(Device.self, from: #"""
            {"name": "pc", "wake": {"auto": true},
             "blocked": "gaming (game.exe)", "blocked_reason": {"code": "process", "args": {"program": "game.exe", "n": 3}}}
            """#.data)
        #expect(device.wakeable)
        #expect(device.autoWake)
        #expect(device.blockedReason == Reason(code: "process", args: ["program": "game.exe"]))

        let job = try decoder.decode(Job.self, from: #"""
            {"id": "j1", "spec": {"project": "web", "name": "e2e", "shards": 4, "shard": 2},
             "waiting": "no device fits", "waiting_reason": {"code": "no_device"},
             "timings": {"run": "1m30s"},
             "estimates": [{"device": "pc", "eligible": false, "reason": "too few CPUs",
                            "reason_code": {"code": "too_few_cpus", "args": {"need": "8"}},
                            "basis": "median of 5 runs", "basis_code": {"code": "median", "args": {"n": "5"}}, "run": "2m"}]}
            """#.data)
        #expect(job.waitingReason == Reason(code: "no_device", args: [:]))
        #expect(job.runTime == 90)
        #expect(job.spec.shards == 4)
        #expect(job.spec.shard == 2)
        #expect(job.spec.label == "e2e 2/4")
        #expect(job.estimates.first?.reasonCode == Reason(code: "too_few_cpus", args: ["need": "8"]))
        #expect(job.estimates.first?.basis == "median of 5 runs")
        #expect(job.estimates.first?.basisCode?.code == "median")
        #expect(job.estimates.first?.run == 120)

        let status = try decoder.decode(LocalStatus.self, from: #"""
            {"device": "mac", "hub": "https://hub.example:8443", "hub_reachable": true,
             "connected_since": "2026-12-18T08:00:00Z", "blocked_reason": {"code": "battery"}}
            """#.data)
        #expect(status.hub == "https://hub.example:8443")
        #expect(status.connectedSince == RFC3339.parse("2026-12-18T08:00:00Z"))
        #expect(status.blockedReason?.code == "battery")
    }

    @Test func extensionAndPlacement() throws {
        let device = try decoder.decode(Device.self, from: #"""
            {"name": "pc", "online": true, "paused": "",
             "extension": {"until": "2026-12-25T00:00:00Z", "by": "mac", "then": "after-job"}}
            """#.data)
        let until = Make.at("2026-12-25T01:00:00+01:00")
        #expect(device.extended == Extension(until: until, by: "mac", then: .afterJob))
        #expect(device.extended(at: until - 60) != nil)
        #expect(device.extended(at: until) == nil)

        let job = try decoder.decode(Job.self, from: #"""
            {"id": "j1", "state": "queued", "placement": {"device": "pc", "first": true, "by": "mac"},
             "estimates": [{"device": "pc", "eligible": false, "can_force": true}]}
            """#.data)
        #expect(job.placement == Placement(device: "pc", first: true, by: "mac"))
        #expect(job.estimates.single?.canForce == true)
    }

    @Test func oldAnswersStillDecode() throws {
        let device = try decoder.decode(Device.self, from: Fixtures.device.data)
        #expect(device.extended == nil)
        #expect(device.blockedReason == nil)
        #expect(!device.autoWake)
        let job = try decoder.decode(Job.self, from: #"{"id": "j1", "waiting_reason": {"args": {"x": "y"}}}"#.data)
        #expect(job.waitingReason == nil)
        #expect(job.placement == nil)
        #expect(job.runTime == nil)
        #expect(job.spec.label == "")
        let status = try decoder.decode(LocalStatus.self, from: #"{"device": "mac"}"#.data)
        #expect(status.hub == nil)
        #expect(status.connectedSince == nil)
    }

    // MARK: Requests

    @Test func jobQueryString() {
        let query = JobQuery(
            states: [.failed, .timedOut], project: "a b", device: "pc",
            since: RFC3339.parse("2026-12-15T00:00:00+01:00"), until: RFC3339.parse("2026-12-16T00:00:00+01:00"),
            before: "j9", limit: 50)
        #expect(query.queryItems.map { "\($0.name)=\($0.value ?? "")" } == [
            "state=failed,timed_out", "project=a b", "device=pc",
            "since=2026-12-14T23:00:00Z", "until=2026-12-15T23:00:00Z", "before=j9", "limit=50",
        ])
        #expect(JobQuery().queryItems.isEmpty)
    }

    @Test func statisticsRequest() async throws {
        let agent = try StubAgent { _ in .init(chunks: [try! SharedFixture.data("stats.json")]) }
        let stats = try await agent.backend.stats(
            from: RFC3339.parse("2026-12-14T00:00:00+01:00")!, to: RFC3339.parse("2026-12-21T00:00:00+01:00")!,
            bucket: .hour, timeZone: "Europe/Berlin", group: .project)
        #expect(stats.totals.count == 2)
        let url = try #require(agent.requests.first?.url)
        #expect(url.path() == "/v1/stats")
        #expect(url.query(percentEncoded: true) ==
            "from=2026-12-13T23:00:00Z&to=2026-12-20T23:00:00Z&bucket=hour&tz=Europe/Berlin&group=project")
    }

    @Test func jobsRequest() async throws {
        let agent = try StubAgent { _ in .init(chunks: [#"[{"id": "j1", "state": "failed"}, {"broken": true}]"#.data]) }
        let jobs = try await agent.backend.jobs(JobQuery(states: [.failed], limit: 2))
        #expect(jobs.map(\.id) == ["j1"])
        #expect(agent.requests.map { $0.url.query() ?? "" } == ["state=failed&limit=2"])
    }

    @Test func placingJobsAndExtendingDevices() async throws {
        let agent = try StubAgent { _ in .init(chunks: ["{}".data]) }
        try await agent.backend.place(job: "j 1", Placement(device: "pc", force: true, first: true, by: "mac"))
        try await agent.backend.place(job: "j1", .none)
        try await agent.backend.extend(device: "pc", until: Make.at("2026-12-25T01:00:00+01:00"))
        try await agent.backend.endExtension(device: "pc")
        #expect(agent.requests.map { "\($0.method) \($0.url.path(percentEncoded: true)) \(String(decoding: $0.body, as: UTF8.self))" } == [
            #"PUT /v1/jobs/j%201/placement {"device":"pc","first":true,"force":true}"#,
            "PUT /v1/jobs/j1/placement {}",
            #"PUT /v1/devices/pc/extension {"until":"2026-12-25T00:00:00Z"}"#,
            "DELETE /v1/devices/pc/extension ",
        ])
    }

    @Test func aRefusedPlacementSaysWhy() async throws {
        let agent = try StubAgent { _ in
            .init(status: 409, chunks: [#"{"code": "not_possible", "message": "too little memory", "reason": {"code": "too_little_memory"}}"#.data])
        }
        let refused = BackendError.notPossible(Reason(code: "too_little_memory"), message: "too little memory")
        await #expect(throws: refused) { try await agent.backend.place(job: "j1", Placement(device: "mac")) }
        let de = try Catalog.texts("de")
        #expect(de.loadProblem(refused) == de.reason(Reason(code: "too_little_memory"), fallback: nil))
    }

    @Test func refusedSettingsCarryEveryFieldMessage() async throws {
        let agent = try StubAgent { _ in .init(status: 400, chunks: [try! SharedFixture.data("settings-refused.json")]) }
        await #expect(throws: BackendError.refused(
            fields: ["limits.cpus": "must be from 1 to 12", "cache_limit": "must be at least 2.0 GiB"],
            message: "settings out of bounds")
        ) {
            try await agent.backend.putSettings(LocalSettingsUpdate(cpus: 20, cacheLimit: ByteCount(1 << 30)))
        }
        let sent = try #require(agent.requests.first)
        #expect(sent.method == "PUT")
        #expect(try JSONSerialization.jsonObject(with: sent.body) as? NSDictionary
            == ["limits": ["cpus": 20], "cache_limit": 1 << 30] as NSDictionary)
    }

    @Test func settingsUpdateSendsOnlyWhatChanged() throws {
        let update = LocalSettingsUpdate(whileActive: .away)
        #expect(try JSONSerialization.jsonObject(with: update.json()) as? NSDictionary == ["while_active": "away"] as NSDictionary)
        let limits = LocalSettingsUpdate(memory: ByteCount(8 << 30), gpu: false)
        #expect(try JSONSerialization.jsonObject(with: limits.json()) as? NSDictionary
            == ["limits": ["memory": 8 << 30, "gpu": false]] as NSDictionary)
    }

    @Test func clearingTheCacheWhileAJobRunsIsBusy() async throws {
        let busy = try StubAgent { _ in .init(status: 409, chunks: [#"{"code": "busy", "message": "a job is running"}"#.data]) }
        await #expect(throws: BackendError.busy) { try await busy.backend.clearCache() }
        let free = try StubAgent { _ in .init(chunks: [#"{"freed": 1234}"#.data]) }
        #expect(try await free.backend.clearCache() == ByteCount(1234))
        #expect(free.requests.first?.method == "POST")
        #expect(free.requests.first?.url.path() == "/v1/local/cache/clear")
    }

    @Test func logPageAndFollow() async throws {
        let agent = try StubAgent { seen in
            seen.url.query()?.contains("follow=1") == true
                ? .init(chunks: ["line 1\n".data, "line 2\n".data])
                : .init(chunks: ["grüße\n".data])
        }
        let page = try await agent.backend.log(job: "j 1", offset: 10)
        #expect(page == LogChunk(text: "grüße\n", next: 10 + 8))
        var followed = ""
        for try await piece in agent.backend.followLog(job: "j 1", offset: 18) { followed += piece }
        #expect(followed == "line 1\nline 2\n")
        #expect(agent.requests.map { $0.url.absoluteString } == [
            "http://127.0.0.1:7444/v1/jobs/j%201/logs?offset=10",
            "http://127.0.0.1:7444/v1/jobs/j%201/logs?offset=18&follow=1",
        ])
    }

    @Test func devicesAndJobsAreChanged() async throws {
        let agent = try StubAgent { _ in .init(status: 204) }
        try await agent.backend.cancel(job: "j1")
        try await agent.backend.setAutoWake(device: "my pc", enabled: true)
        try await agent.backend.sendPresence(PresenceReport(fullscreen: true, idle: 90))
        let sent = agent.requests
        #expect(sent.map { "\($0.method) \($0.url.path(percentEncoded: true))" } == [
            "POST /v1/jobs/j1/cancel",
            "PUT /v1/devices/my%20pc/wake",
            "POST /v1/local/presence",
        ])
        #expect(String(decoding: sent[1].body, as: UTF8.self) == #"{"auto":true}"#)
        #expect(try JSONSerialization.jsonObject(with: sent[2].body) as? NSDictionary
            == ["fullscreen": true, "idle": "90s"] as NSDictionary)
    }

    // MARK: Mock

    @Test func busyMockHasFiftyWaitingJobsAndCountsItsHistory() async throws {
        let mock = MockBackend(scenario: .busy)
        let queued = try await mock.jobs(JobQuery(states: [.queued]))
        #expect(queued.count == 50)
        let now = Date.now
        let finished = try await mock.jobs(JobQuery(since: now - 8 * 86400, limit: 10_000))
            .filter { $0.state.isTerminal && ($0.finished ?? .distantPast) >= now - 7 * 86400 }
        let stats = try await mock.stats(from: now - 7 * 86400, to: now + 60, bucket: .day, timeZone: "Europe/Berlin", group: .device)
        #expect(stats.totals.reduce(0) { $0 + $1.jobs } == finished.count)
        #expect(!stats.buckets.isEmpty)
    }

    @Test func mockSettingsKeepTheAgentsBounds() async throws {
        let mock = MockBackend(scenario: .normal)
        let settings = try await mock.settings()
        await #expect(throws: BackendError.self) {
            try await mock.putSettings(LocalSettingsUpdate(cpus: Double(settings.hardware.cpus + 1)))
        }
        let changed = try await mock.putSettings(LocalSettingsUpdate(cpus: 2))
        #expect(changed.limits.cpus == 2)
    }

    @Test func emptyMockHasOneDeviceAndNoJobs() async throws {
        let mock = MockBackend(scenario: .empty)
        #expect(try await mock.devices().count == 1)
        #expect(try await mock.jobs().isEmpty)
    }
}

/// Wire examples shared with the Windows tests: both apps read the same hub and agent answers.
enum SharedFixture {
    static func data(_ name: String) throws -> Data {
        let tests = URL(filePath: #filePath).deletingLastPathComponent()
        return try Data(contentsOf: tests.appending(path: "../../../windows/PCN.Core.Tests/Fixtures/\(name)").standardized)
    }
}

/// A local agent answered by `StubProtocol`, with its own token so tests can run side by side.
struct StubAgent {
    let token = UUID().uuidString
    let backend: LocalAPIBackend

    init(_ reply: @escaping @Sendable (StubProtocol.Seen) -> StubProtocol.Reply) throws {
        let dir = FileManager.default.temporaryDirectory.appending(path: "pcn-tests-\(token)")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let file = dir.appending(path: "local-api.json")
        try #"{"url": "http://127.0.0.1:7444", "token": "\#(token)"}"#.data.write(to: file)
        StubProtocol.register(token: token, reply: reply)
        backend = LocalAPIBackend(configFile: file, protocolClasses: [StubProtocol.self])
    }

    var requests: [StubProtocol.Seen] { StubProtocol.requests(token: token) }
}

@Suite("The whole queue")
struct WholeQueueTests {
    private static func job(_ i: Int, _ state: String) -> String {
        let id = String(format: "j%04d", i)
        let created = String(format: "2026-12-18T10:%02d:%02dZ", i / 60 % 60, i % 60)
        return #"{"id": "\#(id)", "state": "\#(state)", "spec": {"project": "p", "name": "n\#(i)"}, "created": "\#(created)"}"#
    }

    @Test func theWholeQueueIsReadNotOnlyTheNewestHundred() async throws {
        let queued = (0..<150).map { Self.job($0, "queued") }
        let agent = try StubAgent { seen in
            let open = seen.url.query?.contains("state=") == true
            let list = open ? queued : Array(queued.dropFirst(50)) + [Self.job(900, "succeeded")]
            return StubProtocol.Reply(chunks: [("[" + list.joined(separator: ",") + "]").data])
        }
        let jobs = try await agent.backend.jobs()
        #expect(jobs.filter { $0.state == .queued }.count == 150)
        #expect(jobs.filter { $0.state == .succeeded }.count == 1)
        #expect(Set(jobs.map(\.id)).count == 151)
        #expect(agent.requests.contains { $0.url.query == "state=queued,assigned,running&limit=1000" })
    }
}
