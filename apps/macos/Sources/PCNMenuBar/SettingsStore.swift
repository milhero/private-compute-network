import Foundation
import Observation
import PCNKit

/// The app's settings, kept in `UserDefaults` and shared by every view. A change is stored at
/// once; a new language or format gives new texts at once, without a restart.
@MainActor
@Observable
final class SettingsStore {
    private let defaults: UserDefaults

    var settings: AppSettings {
        didSet {
            guard settings != oldValue else { return }
            save()
            if settings.showInDock != oldValue.showInDock { AppVisibility.apply(settings) }
            if settings.theme != oldValue.theme { AppVisibility.applyTheme(settings.theme) }
            if settings.language != oldValue.language || settings.formats != oldValue.formats {
                texts = AppTexts.make(language: settings.language, formats: settings.formats)
            }
        }
    }

    /// The words and formats of the chosen language.
    private(set) var texts: Texts

    /// The one store of the app; the app delegate needs it before any view exists.
    static let shared = SettingsStore()

    init(defaults: UserDefaults = .standard) {
        self.defaults = defaults
        let stored = AppSettings.keys.reduce(into: [String: Any]()) { values, key in
            if let value = defaults.object(forKey: key) { values[key] = value }
        }
        let settings = AppSettings.load(stored)
        self.settings = settings
        texts = AppTexts.make(language: settings.language, formats: settings.formats)
    }

    /// Shows or hides the menu bar or Dock icon; turning off the last one turns the other on.
    func setIcon(_ icon: AppSettings.Icon, on: Bool) {
        var s = settings
        if icon == .menuBar { s.showInMenuBar = on } else { s.showInDock = on }
        (s.showInMenuBar, s.showInDock) = AppSettings.visibility(menuBar: s.showInMenuBar, dock: s.showInDock, changed: icon)
        settings = s
    }

    private func save() {
        let values = settings.values
        for key in AppSettings.keys {
            if let value = values[key] { defaults.set(value, forKey: key) } else { defaults.removeObject(forKey: key) }
        }
    }
}
