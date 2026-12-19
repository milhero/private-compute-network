import AppKit
import PCNKit
import SwiftUI

/// The icon in the menu bar: a template image for the state, so macOS draws it in the menu
/// bar's own colour, and a label that says the state for VoiceOver.
struct MenuBarIcon: View {
    let state: MenuBarState
    let label: String

    var body: some View {
        Group {
            if let image = Self.image(state.iconName) {
                Image(nsImage: image)
            } else {
                // Under `swift run` there is no bundle with the images.
                Image(systemName: state.symbolName)
            }
        }
        .accessibilityLabel(label)
    }

    @MainActor private static var cache: [String: NSImage] = [:]

    /// The 18 pt image with its 1x and 2x pixels, from Resources/MenuBar in the app bundle.
    @MainActor static func image(_ name: String) -> NSImage? {
        if let cached = cache[name] { return cached }
        let image = NSImage(size: NSSize(width: 18, height: 18))
        for suffix in ["", "@2x"] {
            guard let url = Bundle.main.url(forResource: name + suffix, withExtension: "png", subdirectory: "MenuBar"),
                  let rep = NSImageRep(contentsOf: url) else { continue }
            rep.size = image.size
            image.addRepresentation(rep)
        }
        guard !image.representations.isEmpty else { return nil }
        image.isTemplate = true
        cache[name] = image
        return image
    }
}
