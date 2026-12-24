import AppKit
import PCNKit
import SwiftUI

/// The app's colors, every one taken from `Tokens` in its light and dark value; no color is
/// written anywhere else. Each of the four that are not gray has one meaning: computes, failed, out
/// of the ordinary, done.
enum Palette {
    static let background = pair(Tokens.Light.background, Tokens.Dark.background)
    static let sidebar = pair(Tokens.Light.sidebar, Tokens.Dark.sidebar)
    static let card = pair(Tokens.Light.card, Tokens.Dark.card)
    static let selection = pair(Tokens.Light.selection, Tokens.Dark.selection)
    static let hover = pair(Tokens.Light.hover, Tokens.Dark.hover)
    static let line = pair(Tokens.Light.line, Tokens.Dark.line)
    static let text = pair(Tokens.Light.text, Tokens.Dark.text)
    static let secondaryText = pair(Tokens.Light.textSecondary, Tokens.Dark.textSecondary)
    static let accent = pair(Tokens.Light.accent, Tokens.Dark.accent)
    static let onAccent = pair(Tokens.Light.onAccent, Tokens.Dark.onAccent)
    static let failure = pair(Tokens.Light.failure, Tokens.Dark.failure)
    static let attention = pair(Tokens.Light.attention, Tokens.Dark.attention)
    static let done = pair(Tokens.Light.done, Tokens.Dark.done)

    static func color(for mark: Mark) -> Color {
        switch mark {
        case .computing: accent
        case .failed: failure
        case .special: attention
        case .done, .away: done
        case .waiting, .paused: secondaryText
        }
    }

    /// The same color for a part of the machine in every chart: processor, graphics, memory.
    static func series(_ sensor: String) -> Color {
        sensor == DevicePage.memory ? done : sensor.hasPrefix("gpu") ? text : accent
    }

    /// A color from its two token values, switching with the appearance it is drawn in.
    static func pair(_ light: UInt32, _ dark: UInt32) -> Color {
        Color(nsColor: nsPair(light, dark))
    }

    /// The same for AppKit views, such as the log's text view.
    static func nsPair(_ light: UInt32, _ dark: UInt32) -> NSColor {
        NSColor(name: nil) { appearance in
            argb(appearance.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua ? dark : light)
        }
    }

    private static func argb(_ value: UInt32) -> NSColor {
        func part(_ shift: UInt32) -> CGFloat { CGFloat((value >> shift) & 0xFF) / 255 }
        return NSColor(srgbRed: part(16), green: part(8), blue: part(0), alpha: part(24))
    }
}

extension MenuBarState {
    /// The symbol in the header of the menu bar view.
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
