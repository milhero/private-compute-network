import Foundation
import Synchronization

/// Numbers the loads of one kind on a page. An answer that arrives after the answer to a newer
/// load is dropped: a quick switch from month to week must end on the week.
public final class Latest: Sendable {
    private let current = Mutex(0)

    public init() {}

    /// Starts a load and returns its ticket.
    public func next() -> Int { current.withLock { $0 += 1; return $0 } }

    /// Whether no load was started after the one with this ticket.
    public func isCurrent(_ ticket: Int) -> Bool { current.withLock { $0 == ticket } }
}

/// Collects a log as it arrives and keeps only its end, cut at the start of a line where it can
/// be. The pane takes the text a few times a second rather than once per piece, so a long log
/// that arrives in thousands of pieces is drawn a few times, not thousands.
public final class LogBuffer {
    /// The most bytes kept.
    public let limit: Int
    private var bytes: [UInt8] = []
    private var changed = false

    public init(limit: Int) { self.limit = limit }

    public var isEmpty: Bool { bytes.isEmpty }

    public func append(_ piece: String) {
        guard !piece.isEmpty else { return }
        bytes.append(contentsOf: piece.utf8)
        changed = true
        // Trimmed now and then while pieces come in; take() trims to the limit.
        if bytes.count > 2 * limit { trim() }
    }

    /// The text to draw, or nil when nothing arrived since the last call.
    public func take() -> String? {
        guard changed else { return nil }
        changed = false
        trim()
        return String(decoding: bytes, as: UTF8.self)
    }

    public func clear() {
        bytes.removeAll(keepingCapacity: false)
        changed = false
    }

    private func trim() {
        guard bytes.count > limit else { return }
        var start = bytes.count - limit
        // Keep whole lines: begin after the first line break at or past the cut.
        if let line = bytes[(start - 1)...].firstIndex(of: UInt8(ascii: "\n")), line + 1 < bytes.count {
            start = line + 1
        } else {
            // One long line: never begin inside a letter's bytes.
            while start < bytes.count, bytes[start] & 0b1100_0000 == 0b1000_0000 { start += 1 }
        }
        bytes.removeFirst(start)
    }
}
