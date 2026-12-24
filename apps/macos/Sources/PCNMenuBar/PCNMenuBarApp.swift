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
    @State private var data: PageData
    @State private var device: DeviceSettings

    init() {
        let backend = AppLaunch.makeBackend()
        let settings = SettingsStore.shared
        let model = NetworkModel(backend: backend) { Setup().state }
        let notifier = JobNotifier(settings: settings)
        let loginItem = LoginItem()
        let data = PageData(backend: backend)
        let device = DeviceSettings(backend: backend)
        model.onJobFinished = {
            notifier.post($0)
            data.dataChanged()
        }
        model.start()
        _model = State(initialValue: model)
        _notifier = State(initialValue: notifier)
        _loginItem = State(initialValue: loginItem)
        _settings = State(initialValue: settings)
        _data = State(initialValue: data)
        _device = State(initialValue: device)

        // The agent needs to know whether someone works at this Mac or plays full screen.
        let reporter = PresenceReporter(backend: backend, source: MacPresenceSource()) { @MainActor in
            model.connection == .connected
        }
        Task.detached(priority: .utility) { await reporter.run() }

        MainWindowController.shared.content = {
            AnyView(Self.environment(MainWindow(), model: model, data: data, notifier: notifier, loginItem: loginItem, settings: settings)
                .environment(device))
        }

        if AppLaunch.showsPreviewWindow {
            DispatchQueue.main.async {
                PreviewPanel.show(Self.environment(MenuContentView(isMock: AppLaunch.isMock), model: model, data: data,
                                                   notifier: notifier, loginItem: loginItem, settings: settings))
            }
        }
    }

    var body: some Scene {
        MenuBarExtra(isInserted: menuBarIcon) {
            Self.environment(MenuContentView(isMock: AppLaunch.isMock), model: model, data: data,
                             notifier: notifier, loginItem: loginItem, settings: settings)
        } label: {
            MenuBarIcon(state: model.menuBarState,
                        label: settings.texts.format(.toolTip, settings.texts.headerTitle(model.state)))
        }
        .menuBarExtraStyle(.window)

        Settings {
            Self.environment(SettingsView(), model: model, data: data, notifier: notifier, loginItem: loginItem, settings: settings)
                .environment(device)
        }
    }

    /// The menu bar icon follows the setting; removing it (⌘-drag out of the menu bar) turns
    /// the Dock icon on when that was off.
    private var menuBarIcon: Binding<Bool> {
        Binding(get: { settings.settings.showInMenuBar }, set: { settings.setIcon(.menuBar, on: $0) })
    }

    private static func environment(_ view: some View, model: NetworkModel, data: PageData, notifier: JobNotifier,
                                    loginItem: LoginItem, settings: SettingsStore) -> some View {
        view
            .environment(model)
            .environment(data)
            .environment(WindowState.shared)
            .environment(notifier)
            .environment(loginItem)
            .environment(settings)
            .modifier(LookFromSettings(settings: settings))
    }
}

/// Hands the texts of the chosen language to every view, and new ones when the settings change.
/// Controls of the system take the design's accent.
private struct LookFromSettings: ViewModifier {
    let settings: SettingsStore

    func body(content: Content) -> some View {
        content
            .environment(\.texts, settings.texts)
            .tint(Palette.accent)
    }
}

final class AppDelegate: NSObject, NSApplicationDelegate {
    @MainActor
    func applicationDidFinishLaunching(_ notification: Notification) {
        // The bundle starts without a Dock icon (LSUIElement); show one if the user chose that.
        let settings = SettingsStore.shared.settings
        AppVisibility.apply(settings)
        AppVisibility.applyTheme(settings.theme)
        Services.restartAfterUpdate()
        if let file = AppLaunch.picture {
            if !AppLaunch.showsPreviewWindow { MainWindowController.shared.show() }
            Task { await WindowPicture.take(to: file) }
            return
        }
        // Without a menu bar icon the window is the only way in, so it opens at launch.
        if !settings.showInMenuBar { MainWindowController.shared.show() }
    }

    /// Opening the app again (Finder, Spotlight, the Dock) shows the window.
    @MainActor
    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows: Bool) -> Bool {
        if !hasVisibleWindows { MainWindowController.shared.show() }
        return false
    }
}
