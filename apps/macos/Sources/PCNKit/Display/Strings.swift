import Foundation

/// Looks up the text for a key in the chosen language.
public protocol Strings: Sendable {
    /// The text for the key, or nil when the catalog has none.
    func lookup(_ key: String) -> String?
}

extension Strings {
    /// The text for a key; its name when the catalog lacks it, so a gap shows instead of hiding.
    public func text(_ key: TextKey) -> String { lookup(key.rawValue) ?? key.rawValue }
}

/// The texts of a string catalog (`Localizable.xcstrings`) in one language, English where it has none.
///
/// The app reads the catalog itself instead of asking the bundle, so the language is the one
/// chosen in the app's settings and can change while the app runs.
public struct CatalogStrings: Strings {
    public let language: String
    private let texts: [String: String]

    /// Key → language → text.
    public init(entries: [String: [String: String]], language: String) {
        self.language = language
        texts = entries.compactMapValues { $0[language] ?? $0["en"] }
    }

    public init(catalog: URL, language: String) throws {
        let file = try JSONDecoder().decode(CatalogFile.self, from: Data(contentsOf: catalog))
        let entries = file.strings.mapValues { entry in
            (entry.localizations ?? [:]).compactMapValues { $0.stringUnit?.value }
        }
        self.init(entries: entries, language: language)
    }

    public func lookup(_ key: String) -> String? { texts[key] }
}

/// The parts of the catalog's JSON the app reads.
private struct CatalogFile: Decodable {
    var strings: [String: Entry]

    struct Entry: Decodable {
        var localizations: [String: Localization]?
    }

    struct Localization: Decodable {
        var stringUnit: Unit?
    }

    struct Unit: Decodable {
        var value: String
    }
}

/// The language the app speaks: the Mac's, or one chosen in the settings.
public enum AppLanguage: String, Sendable, CaseIterable, Codable {
    case system
    case de
    case en

    /// The catalog language for this choice on a Mac set to `systemLocale`; English for languages
    /// the app does not have.
    public func code(systemLocale: Locale) -> String {
        switch self {
        case .de: return "de"
        case .en: return "en"
        case .system: return systemLocale.language.languageCode?.identifier == "de" ? "de" : "en"
        }
    }
}

/// Where dates and numbers take their format from: the app's language or the Mac's region.
public enum FormatSource: String, Sendable, CaseIterable, Codable {
    case language
    case system
}
