import Foundation

/// A size in bytes. Sizes travel as plain integers, but the hub also accepts
/// strings such as "512M" or "4G" (binary units), so both are read here.
public struct ByteCount: Sendable, Hashable, Comparable, Decodable {
    public var bytes: Int64

    public init(_ bytes: Int64) { self.bytes = bytes }

    public init(from decoder: any Decoder) throws {
        let container = try decoder.singleValueContainer()
        if let number = try? container.decode(Int64.self) {
            bytes = number
        } else if let number = try? container.decode(Double.self) {
            bytes = Int64(number)
        } else if let text = try? container.decode(String.self), let parsed = ByteCount.parse(text) {
            bytes = parsed.bytes
        } else {
            throw DecodingError.dataCorruptedError(in: container, debugDescription: "Invalid size")
        }
    }

    /// Accepts a plain integer or a number followed by K, M, G or T (binary units), like the hub.
    public static func parse(_ text: String) -> ByteCount? {
        var value = text.trimmingCharacters(in: .whitespaces).uppercased()
        if value.hasSuffix("B") { value.removeLast() }
        if value.hasSuffix("I") { value.removeLast() }
        guard let last = value.last else { return nil }

        let multipliers: [Character: Double] = ["K": 0x1p10, "M": 0x1p20, "G": 0x1p30, "T": 0x1p40]
        var multiplier = 1.0
        if let m = multipliers[last] {
            multiplier = m
            value.removeLast()
        }
        guard let number = Double(value), number >= 0 else { return nil }
        return ByteCount(Int64(number * multiplier))
    }

    public static func < (lhs: ByteCount, rhs: ByteCount) -> Bool { lhs.bytes < rhs.bytes }

    public static let zero = ByteCount(0)
}
