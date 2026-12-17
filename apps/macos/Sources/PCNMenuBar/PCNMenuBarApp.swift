import AppKit
import PCNKit
import SwiftUI

@main
struct PCNMenuBarApp: App {
    @NSApplicationDelegateAdaptor(AppDelegate.self) private var appDelegate
    @State private var model: NetworkModel
    @State private var notifier: JobNotifier
    @State private var loginItem: LoginItem

    init() {
        Preferences.registerDefaults()
        let model = NetworkModel(backend: AppLaunch.makeBackend())
        let notifier = JobNotifier()
        let loginItem = LoginItem()
        model.onJobFinished = { notifier.post($0) }
        model.start()
        _model = State(initialValue: model)
        _notifier = State(initialValue: notifier)
        _loginItem = State(initialValue: loginItem)

        if AppLaunch.showsPreviewWindow {
            DispatchQueue.main.async {
                PreviewPanel.show(Self.content(model: model, notifier: notifier, loginItem: loginItem))
            }
        }
    }

    var body: some Scene {
        MenuBarExtra("Private Compute Network", systemImage: model.menuBarState.symbolName) {
            Self.content(model: model, notifier: notifier, loginItem: loginItem)
        }
        .menuBarExtraStyle(.window)
    }

    private static func content(model: NetworkModel, notifier: JobNotifier, loginItem: LoginItem) -> some View {
        MenuContentView(isMock: AppLaunch.isMock)
            .environment(model)
            .environment(notifier)
            .environment(loginItem)
    }
}

final class AppDelegate: NSObject, NSApplicationDelegate {
    func applicationDidFinishLaunching(_ notification: Notification) {
        // The bundle's LSUIElement already hides the Dock icon; this covers `swift run`.
        NSApp.setActivationPolicy(.accessory)
    }
}
