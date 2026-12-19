import AppKit
import PCNKit

/// Whether the app shows a Dock icon. The menu bar icon is the `MenuBarExtra`'s own
/// `isInserted`; both follow `AppSettings`, where at least one of them stays on.
@MainActor
enum AppVisibility {
    static func apply(_ settings: AppSettings) {
        let policy: NSApplication.ActivationPolicy = settings.showInDock ? .regular : .accessory
        guard NSApp.activationPolicy() != policy else { return }
        NSApp.setActivationPolicy(policy)
    }

    /// Brings a window of this app to the front; without a Dock icon the app is not active by itself.
    static func bringForward() {
        NSApp.activate()
    }
}
