import Foundation

/// Whether a device takes new jobs. Mirrors `api.PauseMode`.
public enum PauseMode: String, Sendable, Hashable, CaseIterable, Decodable {
    case off = ""
    case now = "now"
    case afterJob = "after-job"

    public var isPaused: Bool { self != .off }

    public init(from decoder: any Decoder) throws {
        let text = (try? decoder.singleValueContainer().decode(String.self)) ?? ""
        // A newer agent might add modes; any non-empty value still means "paused".
        self = PauseMode(rawValue: text) ?? (text.isEmpty ? .off : .now)
    }
}
