import Foundation

/// The span the overview and its chart cover.
public enum Period: String, Sendable, CaseIterable, Codable {
    case today
    case week
    case month
}
