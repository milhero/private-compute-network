import Foundation

/// Reconnect delays for the live stream: 1, 2, 4, ... seconds, capped at 30.
public enum Backoff {
    public static func delay(attempt: Int, base: TimeInterval = 1, cap: TimeInterval = 30) -> TimeInterval {
        let exponent = min(max(attempt, 0), 16)
        return min(cap, base * pow(2, Double(exponent)))
    }
}
