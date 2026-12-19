import Foundation
import Testing
@testable import PCNKit

/// The catalog in the source tree, read the way the app reads the copy in its bundle.
enum Catalog {
    static let url = URL(filePath: #filePath).deletingLastPathComponent()
        .appending(path: "../../Resources/Localizable.xcstrings").standardized

    /// Texts in a language, with numbers and dates in that language's usual format, in Berlin.
    static func texts(_ language: String) throws -> Texts {
        Texts(
            strings: try CatalogStrings(catalog: url, language: language),
            locale: Locale(identifier: language == "de" ? "de_DE" : "en_US"),
            timeZone: TimeZone(identifier: "Europe/Berlin")!
        )
    }

    /// Key → language → text, straight from the JSON.
    static func entries() throws -> [String: [String: String]] {
        let json = try JSONSerialization.jsonObject(with: Data(contentsOf: url)) as! [String: Any]
        let strings = json["strings"] as! [String: [String: Any]]
        return strings.mapValues { entry in
            let localizations = entry["localizations"] as? [String: [String: Any]] ?? [:]
            return localizations.compactMapValues { ($0["stringUnit"] as? [String: Any])?["value"] as? String }
        }
    }
}

@Suite("The string catalog")
struct CatalogTests {
    /// "{0}", "{1}" and "{name}" in a text, which both languages have to use alike.
    private func placeholders(_ text: String) -> [String] {
        text.matches(of: #/\{[a-z_0-9]+\}/#).map { String($0.output) }.sorted()
    }

    @Test func everyKeyHasEnglishAndGermanWithTheSamePlaceholders() throws {
        let entries = try Catalog.entries()
        for key in TextKey.allCases {
            let en = entries[key.rawValue]?["en"] ?? ""
            let de = entries[key.rawValue]?["de"] ?? ""
            #expect(!en.isEmpty, "\(key.rawValue) has no English")
            #expect(!de.isEmpty, "\(key.rawValue) has no German")
            #expect(placeholders(en) == placeholders(de), "\(key.rawValue): \(en) / \(de)")
        }
    }

    @Test func theCatalogHasNoKeyTheCodeDoesNotKnow() throws {
        let known = Set(TextKey.allCases.map(\.rawValue))
        #expect(Set(try Catalog.entries().keys).subtracting(known).sorted() == [])
    }

    /// Both apps say the same: every key of the Windows app is here too.
    @Test func theMacHasEveryWindowsKey() throws {
        let resw = URL(filePath: #filePath).deletingLastPathComponent()
            .appending(path: "../../../windows/PCN.Tray/Strings/en-US/Resources.resw").standardized
        let windows = Set(try String(contentsOf: resw, encoding: .utf8).matches(of: #/<data name="([^"]+)"/#).map { String($0.output.1) })
        #expect(windows.count > 300)
        #expect(windows.subtracting(TextKey.allCases.map(\.rawValue)).sorted() == [])
    }

    @Test func aMissingTranslationFallsBackToEnglish() {
        let strings = CatalogStrings(entries: ["A": ["en": "Hello"], "B": ["en": "Hi", "de": "Hallo"]], language: "de")
        #expect(strings.lookup("A") == "Hello")
        #expect(strings.lookup("B") == "Hallo")
        #expect(strings.lookup("C") == nil)
    }

    @Test func aMissingKeyShowsItsName() {
        let strings = CatalogStrings(entries: [:], language: "en")
        #expect(strings.text(.headerReady) == "Header_Ready")
    }
}
