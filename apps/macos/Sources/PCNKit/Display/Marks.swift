/// The sign in front of a device or a job. Each has its own shape, so the state never hangs on the
/// color alone.
public enum Mark: Sendable, Hashable, CaseIterable {
    /// Computes: a filled circle in the accent.
    case computing
    /// Failed: a red cross.
    case failed
    /// Out of the ordinary: an amber diamond.
    case special
    /// Done: a gray tick.
    case done
    /// Waits or is ready: a hollow ring.
    case waiting
    /// Away: the ring, fainter.
    case away
    /// Takes no jobs: two bars.
    case paused

    public init(_ device: DeviceShow) {
        self = switch device {
        case .computing: .computing
        case .paused, .blocked: .paused
        case .offline, .notSetUp: .away
        case .ready: .waiting
        }
    }

    public init(_ job: JobState) {
        self = switch job {
        case .assigned, .running: .computing
        case .failed, .timedOut, .lost: .failed
        case .succeeded: .done
        case .cancelled: .away
        case .queued, .unknown: .waiting
        }
    }
}
