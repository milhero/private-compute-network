import AppKit
import SwiftUI

/// Development aid: with `--preview-window` the content of the menu bar window
/// also opens in a floating panel that stays open. This lets you check the
/// design, or capture it with `screencapture -l`, without clicking the menu bar
/// (macOS gives apps no way to open their own menu bar window programmatically).
@MainActor
enum PreviewPanel {
    private static var panel: NSPanel?

    static func show(_ content: some View) {
        let controller = NSHostingController(
            rootView: content
                .background(MenuMaterial())
                .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
        )
        controller.sizingOptions = .preferredContentSize

        let panel = NSPanel(
            contentRect: .zero,
            styleMask: [.borderless, .nonactivatingPanel],
            backing: .buffered,
            defer: false
        )
        panel.title = "Preview"
        panel.isOpaque = false
        panel.backgroundColor = .clear
        panel.hasShadow = true
        panel.level = .floating
        panel.isMovableByWindowBackground = true
        panel.contentViewController = controller

        // Where the real window opens: top right, just below the menu bar.
        if let screen = NSScreen.main {
            let size = controller.view.fittingSize
            let frame = screen.visibleFrame
            panel.setFrameTopLeftPoint(NSPoint(x: frame.maxX - size.width - 80, y: frame.maxY - 6))
        }
        panel.orderFrontRegardless()
        self.panel = panel
    }
}

/// The translucent background of menus, which the menu bar window uses too.
private struct MenuMaterial: NSViewRepresentable {
    func makeNSView(context: Context) -> NSVisualEffectView {
        let view = NSVisualEffectView()
        view.material = .menu
        view.blendingMode = .behindWindow
        view.state = .active
        return view
    }

    func updateNSView(_ view: NSVisualEffectView, context: Context) {}
}
