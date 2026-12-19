import Foundation
import Testing
@testable import PCNKit

@Suite("What the Details of a job show")
struct JobDetailsTests {
    private let en = try! Catalog.texts("en")
    private let de = try! Catalog.texts("de")

    private let open = """
        {"id": "j-1", "state": "running", "device": "pc", "forecast": "10m0s", "started": "2026-12-19T14:00:00Z",
         "spec": {"project": "web-shop", "name": "api-tests"},
         "comparison": [
           {"device": "pc", "eligible": true, "run": "10m0s", "basis_code": {"code": "runs_here"}},
           {"device": "laptop", "eligible": true, "busy": true, "run": "12m10s", "basis_code": {"code": "runs_elsewhere"}},
           {"device": "box", "eligible": true, "wake": "1m0s", "run": "10m0s", "basis_code": {"code": "no_history"}},
           {"device": "mac", "eligible": false, "run": "15m0s", "reason": "too little memory", "reason_code": {"code": "too_little_memory"}},
           {"device": "vps", "eligible": false, "reason": "avoided by the project", "reason_code": {"code": "avoided"}}]}
        """

    private func job(_ json: String) throws -> Job { try JSONDecoder().decode(Job.self, from: Data(json.utf8)) }

    private func pc(load: String) throws -> Device {
        try JSONDecoder().decode(Device.self, from: Data("{\"name\": \"pc\", \"load\": \(load)}".utf8))
    }

    private func lines(_ details: JobDetails) -> [String] {
        details.comparison.map { ([$0.device, $0.time] + [$0.note].compactMap(\.self)).joined(separator: " | ") }
    }

    @Test func aRunningJobShowsItsUsageAndWhatTheHubExpected() throws {
        let device = try pc(load: """
            {"cpu_percent": 30, "jobs": {"j-1": {"cpus": 2.84, "memory": 3328599654, "cpu_limit": 6, "memory_limit": 8589934592}, "j-2": {"cpus": 9}}}
            """)
        let details = try #require(en.details(job(open), device: device))
        #expect(details.usage == "2.8 of 6 cores · 3.1 GB of 8 GB")
        #expect(try de.details(job(open), device: device)?.usage == "2,8 von 6 Kernen · 3,1 GB von 8 GB")
        #expect(lines(details) == [
            "pc | expected 10 min",
            "laptop | about 12 min | Was busy",
            "box | no history | Was asleep",
            "mac | about 15 min | Too little memory",
            "vps | no history | Avoided by the job",
        ])
        #expect(details.comparison.map(\.own) == [true, false, false, false, false])
    }

    @Test func aFinishedJobKeepsTheComparisonAndShowsTheRealTime() throws {
        var finished = try job(open)
        finished.state = .succeeded
        finished.runTime = 9 * 60
        // Left over from its last sign of life: a finished job uses nothing.
        let details = try #require(try de.details(finished, device: pc(load: #"{"jobs": {"j-1": {"cpus": 2}}}"#)))
        #expect(details.usage == nil)
        #expect(Array(lines(details).prefix(2)) == ["pc | dauerte 9 Min.", "laptop | etwa 12 Min. | War belegt"])
    }

    @Test func olderAgentsAndHubsLeaveOutTheirPart() throws {
        let plain = try job(#"{"id": "j-1", "state": "running", "device": "pc", "spec": {}}"#)
        #expect(try en.details(plain, device: pc(load: "{}")) == nil)
        #expect(en.details(plain, device: nil) == nil)
        let usage = try #require(try en.details(plain, device: pc(load: #"{"jobs": {"j-1": {"cpus": 0.46, "memory": 536870912}}}"#)))
        #expect(usage.usage == "0.5 cores · 512 MB")
        #expect(usage.comparison.isEmpty)
        #expect(try pc(load: #"{"jobs": []}"#).load.jobs.isEmpty)
    }
}
