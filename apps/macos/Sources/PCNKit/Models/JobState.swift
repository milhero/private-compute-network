import Foundation

/// Lifecycle state of a job. Mirrors `api.JobState`.
public enum JobState: String, Sendable, Hashable, Decodable {
    case queued
    case assigned
    case running
    case succeeded
    case failed
    case cancelled
    case timedOut = "timed_out"
    case lost
    case unknown

    public init(from decoder: any Decoder) throws {
        let text = (try? decoder.singleValueContainer().decode(String.self)) ?? ""
        self = JobState(rawValue: text) ?? .unknown
    }

    /// No further transition is possible.
    public var isTerminal: Bool {
        switch self {
        case .succeeded, .failed, .cancelled, .timedOut, .lost: true
        case .queued, .assigned, .running, .unknown: false
        }
    }

    /// The job occupies a device (it may still be fetching its inputs).
    public var isActive: Bool { self == .assigned || self == .running }

    /// The job ended without success, excluding a deliberate cancel.
    public var isFailure: Bool { self == .failed || self == .timedOut || self == .lost }
}
