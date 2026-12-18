import Foundation

/// Why something is as it is, as a code the app translates with its values, e.g.
/// `{"code": "process", "args": {"program": "game.exe"}}`. Sent next to the older English text
/// fields (`blocked`, `waiting`, `reason`, `basis`), which the app shows for codes it does not know.
public struct Reason: Sendable, Hashable, Decodable {
    public var code: String
    public var args: [String: String]

    public init(code: String, args: [String: String] = [:]) {
        self.code = code
        self.args = args
    }

    private enum Keys: String, CodingKey { case code, args }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: Keys.self)
        guard let code = c.nonEmptyString(.code) else {
            throw DecodingError.dataCorruptedError(forKey: .code, in: c, debugDescription: "A reason needs a code")
        }
        self.code = code
        // Only text values are kept; anything else in args is not meant for display.
        args = (try? c.decode(LossyStrings.self, forKey: .args))?.values ?? [:]
    }
}

/// A JSON object of which only the string values are kept.
private struct LossyStrings: Decodable {
    var values: [String: String] = [:]

    private struct Key: CodingKey {
        var stringValue: String
        var intValue: Int? { nil }
        init(stringValue: String) { self.stringValue = stringValue }
        init?(intValue: Int) { nil }
    }

    init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: Key.self)
        for key in c.allKeys {
            if let text = try? c.decode(String.self, forKey: key) { values[key.stringValue] = text }
        }
    }
}
