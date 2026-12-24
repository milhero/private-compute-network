import Foundation
import PCNKit

/// Decides at launch where data comes from: the local agent, or the mock
/// network when started with `--mock` or `PCN_MOCK=1`.
enum AppLaunch {
    static let mockScenario = MockScenario.from(
        arguments: ProcessInfo.processInfo.arguments,
        environment: ProcessInfo.processInfo.environment
    )

    static var isMock: Bool { mockScenario != nil }

    /// `--preview-window` also shows the window content in a floating panel (see PreviewPanel).
    static let showsPreviewWindow = ProcessInfo.processInfo.arguments.contains("--preview-window")

    /// With the mock network, `--page=now`, `history`, `statistics` or `device` opens the window on that
    /// page, and `--page=now+log` or `history+log` with the log of a job beside it, so each page
    /// can be looked at without clicking through the window.
    static let startPage: (page: PageKind, log: Bool)? = {
        guard isMock,
              let argument = ProcessInfo.processInfo.arguments.first(where: { $0.hasPrefix("--page=") }) else { return nil }
        let value = argument.dropFirst("--page=".count)
        let name = value.split(separator: "+").first.map(String.init) ?? ""
        let pages: [String: PageKind] = ["now": .now, "history": .history, "statistics": .statistics, "device": .device]
        guard let page = pages[name] else { return nil }
        return (page, value.hasSuffix("+log"))
    }()

    /// With the mock network, `--settings=thisMac` (or another tab) opens the settings window on
    /// that tab at launch, for the same reason.
    static let settingsTab: SettingsTab? = {
        guard isMock,
              let argument = ProcessInfo.processInfo.arguments.first(where: { $0.hasPrefix("--settings=") }) else { return nil }
        return SettingsTab(rawValue: String(argument.dropFirst("--settings=".count)))
    }()

    /// With the mock network, `--details` shows every job with its details open, for the same reason.
    static let opensDetails = isMock && ProcessInfo.processInfo.arguments.contains("--details")

    /// With the mock network, `--picture=<file>` writes a picture of the window and quits (see WindowPicture).
    static let picture: URL? = {
        guard isMock,
              let argument = ProcessInfo.processInfo.arguments.first(where: { $0.hasPrefix("--picture=") }) else { return nil }
        return URL(filePath: String(argument.dropFirst("--picture=".count)))
    }()

    static func makeBackend() -> any Backend {
        if let mockScenario { return MockBackend(scenario: mockScenario) }
        return LocalAPIBackend()
    }

    /// True inside a .app bundle. Notifications and login items need one.
    static let isBundledApp = Bundle.main.bundleURL.pathExtension == "app" && Bundle.main.bundleIdentifier != nil
}
