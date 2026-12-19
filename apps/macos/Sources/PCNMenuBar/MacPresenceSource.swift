import CoreGraphics
import Foundation
import PCNKit

/// Reads idle time and full-screen apps from the window server. The bounds and owners of other
/// apps' windows need no screen recording permission; only their titles would, and they are not read.
struct MacPresenceSource: PresenceSource {
    func sample() -> PresenceReport? {
        // kCGAnyInputEventType: keyboard, mouse, trackpad and tablet alike.
        guard let anyInput = CGEventType(rawValue: ~0) else { return nil }
        let idle = CGEventSource.secondsSinceLastEventType(.combinedSessionState, eventType: anyInput)
        return PresenceReport(fullscreen: Self.frontAppCoversAScreen(), idle: idle)
    }

    /// Whether the app in front has a window over a whole screen. The window list runs front to
    /// back, so the owner of its first ordinary window is the app in front.
    static func frontAppCoversAScreen() -> Bool {
        guard let list = CGWindowListCopyWindowInfo([.optionOnScreenOnly, .excludeDesktopElements], kCGNullWindowID)
            as? [[String: Any]] else { return false }
        let ordinary = list.filter { ($0[kCGWindowLayer as String] as? Int) == 0 }
        guard let front = ordinary.first?[kCGWindowOwnerPID as String] as? Int32 else { return false }
        let windows = ordinary.compactMap { window -> CGRect? in
            guard window[kCGWindowOwnerPID as String] as? Int32 == front,
                  let bounds = window[kCGWindowBounds as String] as? NSDictionary else { return nil }
            return CGRect(dictionaryRepresentation: bounds as CFDictionary)
        }
        return FullscreenCheck.covers(windows: windows, screens: screens())
    }

    /// The bounds of every active display, in the same coordinates as window bounds.
    private static func screens() -> [CGRect] {
        var count: UInt32 = 0
        guard CGGetActiveDisplayList(0, nil, &count) == .success, count > 0 else { return [] }
        var ids = [CGDirectDisplayID](repeating: 0, count: Int(count))
        guard CGGetActiveDisplayList(count, &ids, &count) == .success else { return [] }
        return ids.prefix(Int(count)).map(CGDisplayBounds)
    }
}
