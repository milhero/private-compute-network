import AppKit
import PCNKit
import SwiftUI

@main
struct PCNMenuBarApp: App {
    @NSApplicationDelegateAdaptor(AppDelegate.self) private var appDelegate
    @State private var model: NetworkModel
    @State private var notifier: JobNotifier
    @State private var loginItem: LoginItem
    @State private var texts = AppTexts.system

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
                PreviewPanel.show(Self.content(model: model, notifier: notifier, loginItem: loginItem, texts: AppTexts.system))
            }
        }
    }

    var body: some Scene {
        MenuBarExtra(texts[.appName], systemImage: model.menuBarState.symbolName) {
            Self.content(model: model, notifier: notifier, loginItem: loginItem, texts: texts)
        }
        .menuBarExtraStyle(.window)
    }

    private static func content(model: NetworkModel, notifier: JobNotifier, loginItem: LoginItem, texts: Texts) -> some View {
        MenuContentView(isMock: AppLaunch.isMock)
            .environment(model)
            .environment(notifier)
            .environment(loginItem)
            .environment(\.texts, texts)
    }
}

final class AppDelegate: NSObject, NSApplicationDelegate {
    func applicationDidFinishLaunching(_ notification: Notification) {
        // The bundle's LSUIElement already hides the Dock icon; this covers `swift run`.
        NSApp.setActivationPolicy(.accessory)
    }
}
