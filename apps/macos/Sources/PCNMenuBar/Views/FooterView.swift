import PCNKit
import SwiftUI

/// Open window, Settings… and Quit, styled like the last items of a system menu.
struct FooterView: View {
    @Environment(NetworkModel.self) private var model
    @Environment(\.texts) private var texts
    @Environment(\.openSettings) private var openSettings
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            if model.connection == .notConfigured(.ready) {
                row(texts[.setUp], shortcut: nil) { Services.setUp() }
            }
            row(texts[.macOpenWindow], shortcut: nil) {
                MainWindowController.shared.show()
            }
            row(texts[.macSettingsEllipsis], shortcut: "⌘,") {
                openSettings()
                AppVisibility.bringForward()
            }
            .keyboardShortcut(",")
            row(texts[.quit], shortcut: "⌘Q") {
                NSApplication.shared.terminate(nil)
            }
            .keyboardShortcut("q")
        }
        .padding(.bottom, 6)
    }

    private func row(_ title: String, shortcut: String?, action: @escaping () -> Void) -> some View {
        Button {
            // The menu bar view closes first, as a menu does.
            dismiss()
            action()
        } label: {
            HStack {
                Text(title)
                    .font(.system(size: 13))
                Spacer()
                if let shortcut {
                    Text(verbatim: shortcut)
                        .font(.system(size: 12))
                        .foregroundStyle(.secondary)
                }
            }
        }
        .buttonStyle(MenuRowStyle())
    }
}
