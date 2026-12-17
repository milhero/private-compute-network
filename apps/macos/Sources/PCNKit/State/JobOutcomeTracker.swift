import Foundation

/// Decides which jobs just finished, so the app can notify about each exactly once.
///
/// A job is reported when it reaches a terminal state that this session saw
/// coming (it was queued or running before), or when it shows up already
/// finished but finished after the app started (it was quick, or the app
/// missed its updates). Jobs that were already done at launch stay quiet.
/// Cancelled jobs are never reported; someone cancelled them on purpose.
public struct JobOutcomeTracker: Sendable {
    private let since: Date
    private var lastState: [String: JobState] = [:]
    private var settled: Set<String> = []

    public init(since: Date) {
        self.since = since
    }

    /// Records the job's current state. Returns true when the job just finished and should be reported.
    public mutating func observe(_ job: Job) -> Bool {
        let previous = lastState[job.id]
        lastState[job.id] = job.state
        guard job.state.isTerminal, !settled.contains(job.id) else { return false }
        settled.insert(job.id)

        guard job.state != .cancelled else { return false }
        if let previous { return !previous.isTerminal }
        if let finished = job.finished { return finished >= since }
        return false
    }

    /// Forgets jobs that are no longer in the newest-first job list, so memory stays bounded.
    public mutating func prune(keeping ids: Set<String>) {
        lastState = lastState.filter { ids.contains($0.key) }
        settled = settled.intersection(ids)
    }
}
