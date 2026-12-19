import Foundation
import PCNKit
import SwiftUI

/// The app's words: the string catalog in the bundle, in the language the settings choose.
enum AppTexts {
    /// The catalog build.sh copies into the bundle; in a debug run from the source tree, the source file.
    static var catalog: URL? {
        if let url = Bundle.main.url(forResource: "Localizable", withExtension: "xcstrings") { return url }
        #if DEBUG
        let source = URL(filePath: #filePath).deletingLastPathComponent()
            .appending(path: "../../../Resources/Localizable.xcstrings").standardized
        if FileManager.default.fileExists(atPath: source.path) { return source }
        #endif
        return nil
    }

    /// Texts in the Mac's language until the app's own settings choose one.
    static let system = make(language: .system, formats: .language)

    static func make(language: AppLanguage, formats: FormatSource) -> Texts {
        guard let catalog, let texts = try? Texts.make(language: language, formats: formats, catalog: catalog) else {
            // Without a catalog the keys show instead of words, so a broken bundle is seen, not hidden.
            return Texts(strings: CatalogStrings(entries: [:], language: "en"))
        }
        return texts
    }
}

extension EnvironmentValues {
    @Entry var texts: Texts = AppTexts.system
}
