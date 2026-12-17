import AppKit
import PCNKit
import SwiftUI

/// The few colours the app uses: one per state, everything else is neutral.
enum Palette {
    static let idle = Color.secondary
    static let computing = Color(nsColor: .systemBlue)
    static let paused = adaptive(dark: NSColor(srgbRed: 1.00, green: 0.75, blue: 0.27, alpha: 1),
                                 light: NSColor(srgbRed: 0.85, green: 0.58, blue: 0.05, alpha: 1))
    static let blocked = Color(nsColor: .systemOrange)
    static let offline = adaptive(dark: NSColor(srgbRed: 0.86, green: 0.42, blue: 0.40, alpha: 1),
                                  light: NSColor(srgbRed: 0.76, green: 0.30, blue: 0.28, alpha: 1))

    static func color(for state: MenuBarState) -> Color {
        switch state {
        case .idle: idle
        case .computing: computing
        case .paused: paused
        case .blocked: blocked
        case .hubUnreachable, .agentNotRunning: offline
        }
    }

    static func color(for activity: DeviceActivity) -> Color {
        switch activity {
        case .idle: idle
        case .computing: computing
        case .paused: paused
        case .blocked: blocked
        case .offline: offline
        }
    }

    private static func adaptive(dark: NSColor, light: NSColor) -> Color {
        Color(nsColor: NSColor(name: nil) { appearance in
            appearance.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua ? dark : light
        })
    }
}

extension MenuBarState {
    /// Template SF Symbols for the menu bar: one family for normal operation,
    /// distinct shapes for states that need attention.
    var symbolName: String {
        switch self {
        case .idle: "point.3.connected.trianglepath.dotted"
        case .computing: "point.3.filled.connected.trianglepath.dotted"
        case .paused: "pause.circle"
        case .blocked: "hand.raised"
        case .hubUnreachable: "network.slash"
        case .agentNotRunning: "circle.dashed"
        }
    }
}
