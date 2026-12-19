import AppKit
import PCNKit
import SwiftUI

@main
struct PCNMenuBarApp: App {
    @NSApplicationDelegateAdaptor(AppDelegate.self) private var appDelegate
    @State private var model: NetworkModel
    @State private var notifier: JobNotifier
    @State private var loginItem: LoginItem
    @State private var settings: SettingsStore

    init() {
        let backend = AppLaunch.makeBackend()
        let settings = SettingsStore()
        let model = NetworkModel(backend: backend)
        let notifier = JobNotifier(settings: settings)
        let loginItem = LoginItem()
        model.onJobFinished = { notifier.post($0) }
        model.start()
        _model = State(initialValue: model)
        _notifier = State(initialValue: notifier)
        _loginItem = State(initialValue: loginItem)
        _settings = State(initialValue: settings)

        // The agent needs to know whether someone works at this Mac or plays full screen.
        let reporter = PresenceReporter(backend: backend, source: MacPresenceSource()) { @MainActor in
            model.connection == .connected
        }
        Task.detached(priority: .utility) { await reporter.run() }

        if AppLaunch.showsPreviewWindow {
            DispatchQueue.main.async {
                PreviewPanel.show(Self.content(model: model, notifier: notifier, loginItem: loginItem, settings: settings))
            }
        }
    }

    var body: some Scene {
        MenuBarExtra(settings.texts[.appName], systemImage: model.menuBarState.symbolName) {
            Self.content(model: model, notifier: notifier, loginItem: loginItem, settings: settings)
        }
        .menuBarExtraStyle(.window)
    }

    private static func content(model: NetworkModel, notifier: JobNotifier, loginItem: LoginItem, settings: SettingsStore) -> some View {
        MenuContentView(isMock: AppLaunch.isMock)
            .environment(model)
            .environment(notifier)
            .environment(loginItem)
            .environment(settings)
            .modifier(TextsFromSettings(settings: settings))
    }
}

/// Hands the texts of the chosen language to every view, and new ones when the language changes.
private struct TextsFromSettings: ViewModifier {
    let settings: SettingsStore

    func body(content: Content) -> some View {
        content.environment(\.texts, settings.texts)
    }
}

final class AppDelegate: NSObject, NSApplicationDelegate {
    func applicationDidFinishLaunching(_ notification: Notification) {
        // The bundle's LSUIElement already hides the Dock icon; this covers `swift run`.
        NSApp.setActivationPolicy(.accessory)
    }
}
