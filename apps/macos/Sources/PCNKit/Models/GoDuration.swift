import Foundation

/// Parses Go duration strings such as "30m0s", "1h2m3.5s", "250ms" or "-1.5h",
/// which is how the hub encodes every duration on the wire.
public enum GoDuration {
    /// Returns the duration in seconds, or nil when the text is not a valid Go duration.
    public static func parse(_ text: String) -> TimeInterval? {
        var rest = Substring(text.trimmingCharacters(in: .whitespaces))
        var sign = 1.0
        if let first = rest.first, first == "-" || first == "+" {
            sign = first == "-" ? -1 : 1
            rest = rest.dropFirst()
        }
        // Go accepts a bare "0" without unit.
        if rest == "0" { return 0 }
        guard !rest.isEmpty else { return nil }

        var total = 0.0
        while !rest.isEmpty {
            let number = rest.prefix { $0.isASCII && ($0.isNumber || $0 == ".") }
            guard !number.isEmpty, number != ".", let value = Double(normalized(number)) else { return nil }
            rest = rest.dropFirst(number.count)

            let unit = rest.prefix { !($0.isASCII && ($0.isNumber || $0 == ".")) }
            guard let scale = unitScale[String(unit)] else { return nil }
            rest = rest.dropFirst(unit.count)

            total += value * scale
        }
        return sign * total
    }

    /// Go allows "1." and ".5"; Double(_:) accepts ".5" but not "1.".
    private static func normalized(_ number: Substring) -> String {
        number.hasSuffix(".") ? number + "0" : String(number)
    }

    private static let unitScale: [String: Double] = [
        "ns": 1e-9,
        "us": 1e-6,
        "\u{00B5}s": 1e-6, // micro sign
        "\u{03BC}s": 1e-6, // Greek mu
        "ms": 1e-3,
        "s": 1,
        "m": 60,
        "h": 3600,
    ]
}
