import AppKit
import PCNKit
import SwiftUI

/// The app's one main window, made and opened by the app itself: from "Open window" in the
/// menu bar view, at launch when there is no menu bar icon, and when the app is opened again
/// from Finder, Spotlight or the Dock. A SwiftUI `Window` scene is not shown at launch for an
/// app that starts without a Dock icon, so the window is an AppKit one hosting the SwiftUI view.
@MainActor
final class MainWindowController: NSObject, NSWindowDelegate {
    static let shared = MainWindowController()

    /// Builds the window's content with every object the views read from the environment.
    var content: (() -> AnyView)?
    private var window: NSWindow?

    static let defaultSize = NSSize(width: 1200, height: 760)
    static let minimumSize = NSSize(width: 960, height: 640)

    func show() {
        let window = self.window ?? make()
        self.window = window
        if AppLaunch.picture != nil {
            window.orderBack(nil)
            return
        }
        window.makeKeyAndOrderFront(nil)
        NSApp.activate()
    }

    private func make() -> NSWindow {
        let window = NSWindow(
            contentRect: NSRect(origin: .zero, size: Self.defaultSize),
            styleMask: [.titled, .closable, .miniaturizable, .resizable, .fullSizeContentView],
            backing: .buffered, defer: false)
        window.contentViewController = NSHostingController(rootView: content?() ?? AnyView(EmptyView()))
        window.titlebarAppearsTransparent = true
        window.titleVisibility = .hidden
        window.contentMinSize = Self.minimumSize
        window.isReleasedWhenClosed = false
        window.delegate = self
        window.setContentSize(Self.defaultSize)
        window.center()
        // Size and place are remembered between launches.
        window.setFrameAutosaveName("MainWindow")
        return window
    }
}
