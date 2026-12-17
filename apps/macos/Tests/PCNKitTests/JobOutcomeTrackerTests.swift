import Foundation
import Testing
@testable import PCNKit

@Suite("Finished job notifications")
struct JobOutcomeTrackerTests {
    let launch = Date(timeIntervalSince1970: 1_800_000_000)

    private func job(_ id: String, _ state: JobState, finished: Date? = nil) -> Job {
        Job(id: id, state: state, finished: finished)
    }

    /// Feeds the jobs in order and returns which of them were reported.
    private func reported(_ jobs: [Job], keeping: Set<String>? = nil, then more: [Job] = []) -> [String] {
        var tracker = JobOutcomeTracker(since: launch)
        var result = jobs.filter { tracker.observe($0) }.map(\.id)
        if let keeping { tracker.prune(keeping: keeping) }
        result += more.filter { tracker.observe($0) }.map(\.id)
        return result
    }

    @Test func reportsATransitionItSaw() {
        #expect(reported([job("a", .running), job("a", .succeeded, finished: launch + 60)]) == ["a"])
    }

    @Test func reportsOnlyOnce() {
        let finished = job("a", .failed, finished: launch + 60)
        #expect(reported([job("a", .running), finished, finished]) == ["a"])
    }

    @Test func staysQuietAboutJobsFinishedBeforeLaunch() {
        #expect(reported([job("old", .succeeded, finished: launch - 600), job("undated", .failed)]).isEmpty)
    }

    @Test func reportsQuickJobsItNeverSawRunning() {
        #expect(reported([job("quick", .timedOut, finished: launch + 5)]) == ["quick"])
    }

    @Test func neverReportsCancelledJobs() {
        #expect(reported([job("a", .running), job("a", .cancelled, finished: launch + 5)]).isEmpty)
    }

    @Test func pruneKeepsJobsStillListed() {
        let result = reported(
            [job("a", .running), job("b", .succeeded, finished: launch + 1)],
            keeping: ["a"],
            then: [job("a", .succeeded, finished: launch + 9)]
        )
        #expect(result == ["b", "a"])
    }
}
