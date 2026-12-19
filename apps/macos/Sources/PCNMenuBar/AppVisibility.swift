import AppKit
import PCNKit

/// How the app shows itself: with or without a Dock icon, light, dark or as the Mac is. The menu
/// bar icon is the `MenuBarExtra`'s own `isInserted`; both icons follow `AppSettings`, where at
/// least one of them stays on.
@MainActor
enum AppVisibility {
    static func apply(_ settings: AppSettings) {
        let policy: NSApplication.ActivationPolicy = settings.showInDock ? .regular : .accessory
        guard NSApp.activationPolicy() != policy else { return }
        NSApp.setActivationPolicy(policy)
    }

    /// Light or dark for every window of the app, the menu bar view included.
    static func applyTheme(_ theme: AppTheme) {
        NSApp.appearance = switch theme {
        case .system: nil
        case .light: NSAppearance(named: .aqua)
        case .dark: NSAppearance(named: .darkAqua)
        }
    }

    /// Brings a window of this app to the front; without a Dock icon the app is not active by itself.
    static func bringForward() {
        NSApp.activate()
    }
}
