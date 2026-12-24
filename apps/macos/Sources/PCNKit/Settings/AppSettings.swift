import Foundation

public enum AppTheme: String, Sendable, CaseIterable, Codable {
    case system, light, dark
}

public enum FontSize: String, Sendable, CaseIterable, Codable {
    case small, normal, large
}

/// The app's own preferences, kept in `UserDefaults`. Whether it opens at login is macOS's to
/// keep (`SMAppService`), not stored here.
public struct AppSettings: Sendable, Hashable {
    /// The format this version writes; a store without a version comes from the menu bar only app.
    public static let currentVersion = 2

    public var language: AppLanguage = .system
    public var formats: FormatSource = .language
    public var theme: AppTheme = .system
    public var fontSize: FontSize = .normal
    public var showInMenuBar = true
    public var showInDock = false
    /// Show a notification when a job fails, times out or is lost.
    public var notifyOnFail = true
    /// Show a notification when a job succeeds.
    public var notifyOnFinish = false
    /// Which device "Wake" targets when several can be woken; nil means the first one.
    public var wakeTarget: String?
    /// The choice under "Pause this Mac", remembered for the next time.
    public var pauseMode: PauseMode = .afterJob
    /// The failed jobs the user marked as settled, the latest last.
    public var settled: [String] = []

    public init() {}

    /// Whether the user wants to hear about a job that ended this way.
    public func notifies(_ state: JobState) -> Bool {
        state.isFailure ? notifyOnFail : state == .succeeded && notifyOnFinish
    }

    /// Marks failed jobs as settled. A failure is only shown for a day, so the last hundred are enough.
    public mutating func settle(_ ids: [String]) {
        var seen = Set<String>()
        settled = (settled + ids).filter { seen.insert($0).inserted }.suffix(100)
    }

    public enum Icon: Sendable {
        case menuBar, dock
    }

    /// The icons after one was switched: at least one stays on, so the app can always be reached.
    /// Turning off the last one turns the other on.
    public static func visibility(menuBar: Bool, dock: Bool, changed: Icon) -> (menuBar: Bool, dock: Bool) {
        guard !menuBar && !dock else { return (menuBar, dock) }
        return changed == .menuBar ? (false, true) : (true, false)
    }

    /// Reads the settings from stored values; anything missing or unknown takes its default.
    public static func load(_ values: [String: Any]) -> AppSettings {
        var s = AppSettings()
        func value<T: RawRepresentable>(_ key: String, _ fallback: T) -> T where T.RawValue == String {
            (values[key] as? String).flatMap(T.init(rawValue:)) ?? fallback
        }
        s.language = value("language", s.language)
        s.formats = value("formats", s.formats)
        s.theme = value("theme", s.theme)
        s.fontSize = value("fontSize", s.fontSize)
        let menuBar = values["showInMenuBar"] as? Bool ?? s.showInMenuBar
        let dock = values["showInDock"] as? Bool ?? s.showInDock
        (s.showInMenuBar, s.showInDock) = menuBar || dock ? (menuBar, dock) : (true, false)
        let finish = values["notifyOnFinish"] as? Bool
        // The menu bar only app had one switch for every finished job; a stored choice keeps meaning both.
        let fail = values["version"] is Int ? values["notifyOnFail"] as? Bool : finish
        s.notifyOnFinish = finish ?? s.notifyOnFinish
        s.notifyOnFail = fail ?? s.notifyOnFail
        if let target = values["wakeTarget"] as? String, !target.isEmpty { s.wakeTarget = target }
        if let mode = (values["pauseMode"] as? String).flatMap(PauseMode.init(rawValue:)), mode.isPaused { s.pauseMode = mode }
        s.settled = values["settled"] as? [String] ?? []
        return s
    }

    /// The values to store; `load` reads them back.
    public var values: [String: Any] {
        var values: [String: Any] = [
            "version": Self.currentVersion,
            "language": language.rawValue,
            "formats": formats.rawValue,
            "theme": theme.rawValue,
            "fontSize": fontSize.rawValue,
            "showInMenuBar": showInMenuBar,
            "showInDock": showInDock,
            "notifyOnFail": notifyOnFail,
            "notifyOnFinish": notifyOnFinish,
            "pauseMode": pauseMode.rawValue,
        ]
        if let wakeTarget { values["wakeTarget"] = wakeTarget }
        if !settled.isEmpty { values["settled"] = settled }
        return values
    }

    /// Every key `values` may hold, so a cleared choice (no wake target) is removed from the store.
    public static let keys = ["version", "language", "formats", "theme", "fontSize", "showInMenuBar", "showInDock",
                              "notifyOnFail", "notifyOnFinish", "pauseMode", "wakeTarget", "settled"]
}
