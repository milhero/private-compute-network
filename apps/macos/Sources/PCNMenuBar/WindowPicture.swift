import AppKit
import ScreenCaptureKit

/// Development aid: with the mock network, `--picture=<file>` writes a PNG of the app's window
/// and quits. An app may picture its own windows without the permission for screen recording,
/// so this works over SSH too. The window opens behind the others and takes no focus. With
/// `--preview-window` it is the view of the menu bar.
@MainActor
enum WindowPicture {
    static func take(to file: URL) async {
        // The mock needs a moment for its first jobs and curves, and the settings window opens after the main one.
        try? await Task.sleep(for: .seconds(4))
        do {
            try await write(to: file)
            exit(EXIT_SUCCESS)
        } catch {
            FileHandle.standardError.write(Data("No picture: \(error)\n".utf8))
            exit(EXIT_FAILURE)
        }
    }

    private static func write(to file: URL) async throws {
        // The newest window is the one asked for: the settings open after the main window. The
        // icon in the menu bar has a window too, a low one.
        let windows = NSApp.windows.filter { $0.isVisible && $0.frame.height > 100 }
        guard let window = windows.max(by: { $0.windowNumber < $1.windowNumber })
        else { throw CocoaError(.featureUnsupported) }
        let content = try await SCShareableContent.currentProcess
        guard let own = content.windows.first(where: { $0.windowID == CGWindowID(window.windowNumber) })
        else { throw CocoaError(.featureUnsupported) }

        let filter = SCContentFilter(desktopIndependentWindow: own)
        let configuration = SCStreamConfiguration()
        configuration.width = Int(filter.contentRect.width * CGFloat(filter.pointPixelScale))
        configuration.height = Int(filter.contentRect.height * CGFloat(filter.pointPixelScale))
        configuration.showsCursor = false
        let image = try await SCScreenshotManager.captureImage(contentFilter: filter, configuration: configuration)
        guard let png = NSBitmapImageRep(cgImage: image).representation(using: .png, properties: [:])
        else { throw CocoaError(.fileWriteUnknown) }
        try png.write(to: file)
    }
}
