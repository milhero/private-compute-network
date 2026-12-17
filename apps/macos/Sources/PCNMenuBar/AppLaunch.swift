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

    static func makeBackend() -> any Backend {
        if let mockScenario { return MockBackend(scenario: mockScenario) }
        return LocalAPIBackend()
    }

    /// True inside a .app bundle. Notifications and login items need one.
    static let isBundledApp = Bundle.main.bundleURL.pathExtension == "app" && Bundle.main.bundleIdentifier != nil
}
