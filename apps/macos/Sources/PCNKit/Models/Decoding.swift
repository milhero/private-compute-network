import Foundation

// The agent and hub are written in Go and evolve independently of this app.
// Decoding is therefore tolerant: unknown fields are ignored, missing or
// malformed optional fields fall back to a default, and a single broken
// element never discards a whole list.

extension JSONDecoder {
    /// A decoder configured for the pcn wire format (RFC 3339 times with optional fractional seconds).
    public static func pcn() -> JSONDecoder {
        let decoder = JSONDecoder()
        decoder.dateDecodingStrategy = .custom { decoder in
            let container = try decoder.singleValueContainer()
            let text = try container.decode(String.self)
            guard let date = RFC3339.parse(text) else {
                throw DecodingError.dataCorruptedError(
                    in: container, debugDescription: "Invalid RFC 3339 time: \(text)")
            }
            return date
        }
        return decoder
    }
}

enum RFC3339 {
    /// Parses times such as "2026-12-17T21:18:03Z" or "2026-12-17T21:18:03.123456789+01:00".
    /// Go's zero time (year 1) is reported as nil, because it means "not set".
    static func parse(_ text: String) -> Date? {
        let fractional = Date.ISO8601FormatStyle(includingFractionalSeconds: true)
        let whole = Date.ISO8601FormatStyle()
        guard let date = (try? fractional.parse(text)) ?? (try? whole.parse(text)) else { return nil }
        return date < goZeroTimeThreshold ? nil : date
    }

    /// Anything before 1971 cannot be a real event time; Go's zero time is 0001-01-01.
    private static let goZeroTimeThreshold = Date(timeIntervalSince1970: 365 * 24 * 3600)
}

extension KeyedDecodingContainer {
    /// Decodes a value or returns the fallback when the key is missing, null or malformed.
    func value<T: Decodable>(_ key: Key, or fallback: T) -> T {
        ((try? decodeIfPresent(T.self, forKey: key)) ?? nil) ?? fallback
    }

    /// Decodes an optional value; missing, null or malformed values become nil.
    func optional<T: Decodable>(_ key: Key) -> T? {
        (try? decodeIfPresent(T.self, forKey: key)) ?? nil
    }

    /// Decodes an optional string and treats the empty string as nil (Go's omitempty counterpart).
    func nonEmptyString(_ key: Key) -> String? {
        guard let text: String = optional(key), !text.isEmpty else { return nil }
        return text
    }

    /// Decodes a list, skipping elements that fail to decode.
    func lossyList<T: Decodable>(_ key: Key) -> [T] {
        ((try? decodeIfPresent(LossyList<T>.self, forKey: key)) ?? nil)?.elements ?? []
    }
}

/// A list that keeps every element that decodes and silently drops the rest.
public struct LossyList<Element: Decodable>: Decodable {
    public var elements: [Element]

    public init(from decoder: any Decoder) throws {
        var container = try decoder.unkeyedContainer()
        var elements: [Element] = []
        while !container.isAtEnd {
            if let element = try? container.decode(Element.self) {
                elements.append(element)
            } else if (try? container.decode(Discarded.self)) == nil {
                // Could not even step over the broken element; stop instead of looping forever.
                break
            }
        }
        self.elements = elements
    }

    /// Accepts any JSON value, so the container can step over an element it could not decode.
    private struct Discarded: Decodable {
        init(from decoder: any Decoder) throws {}
    }
}
