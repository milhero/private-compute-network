import AppKit
import PCNKit
import SwiftUI

/// The app's colours, every one taken from `Tokens` in its light and dark value; no colour is
/// written anywhere else. Colour only says a state: done and ready green, failed red, waiting
/// or blocked orange, paused gray, computing in the accent the user chose.
enum Palette {
    static let background = pair(Tokens.Light.background, Tokens.Dark.background)
    static let sidebar = pair(Tokens.Light.sidebar, Tokens.Dark.sidebar)
    static let card = pair(Tokens.Light.card, Tokens.Dark.card)
    static let selection = pair(Tokens.Light.selection, Tokens.Dark.selection)
    static let hover = pair(Tokens.Light.hover, Tokens.Dark.hover)
    static let line = pair(Tokens.Light.line, Tokens.Dark.line)
    static let text = pair(Tokens.Light.text, Tokens.Dark.text)
    static let secondaryText = pair(Tokens.Light.textSecondary, Tokens.Dark.textSecondary)
    static let tertiaryText = pair(Tokens.Light.textTertiary, Tokens.Dark.textTertiary)
    static let success = pair(Tokens.Light.success, Tokens.Dark.success)
    static let failure = pair(Tokens.Light.failure, Tokens.Dark.failure)
    static let waiting = pair(Tokens.Light.waiting, Tokens.Dark.waiting)
    static let paused = pair(Tokens.Light.paused, Tokens.Dark.paused)

    /// One of `Tokens.accentNames`; an unknown name gives blue.
    static func accent(_ name: String) -> Color {
        let name = Tokens.Light.accents[name] == nil ? AppSettings.defaultAccent : name
        return pair(Tokens.Light.accents[name]!, Tokens.Dark.accents[name]!)
    }

    /// A device's colour by the name the hub gave it; before it gave one, a colour chosen by the
    /// device name, so the device looks the same on every start (as in the Windows app).
    static func device(_ colorName: String?, device: String) -> Color {
        let name = colorName.flatMap { Tokens.Light.devices[$0] == nil ? nil : $0 } ?? stableDeviceColor(device)
        return pair(Tokens.Light.devices[name]!, Tokens.Dark.devices[name]!)
    }

    static func stableDeviceColor(_ device: String) -> String {
        Tokens.deviceNames[device.unicodeScalars.reduce(0) { $0 + Int($1.value) } % Tokens.deviceNames.count]
    }

    static func color(for state: MenuBarState, accent: Color) -> Color {
        switch state {
        case .computing: accent
        case .paused: paused
        case .blocked: waiting
        case .hubUnreachable, .agentNotRunning: failure
        case .idle: success
        }
    }

    static func color(for activity: DeviceActivity, accent: Color) -> Color {
        switch activity {
        case .computing: accent
        case .idle: success
        case .paused: paused
        case .blocked: waiting
        case .offline: failure
        }
    }

    /// A device in the window's sidebar: computing in the accent, ready green, paused gray,
    /// blocked orange, offline red; one that was never set up is gray and drawn faded.
    static func color(for show: DeviceShow, accent: Color) -> Color {
        switch show {
        case .computing: accent
        case .ready: success
        case .paused, .notSetUp: paused
        case .blocked: waiting
        case .offline: failure
        }
    }

    /// Text on an accent surface: black on a light accent, white on the others.
    static func onAccent(_ name: String) -> Color {
        let value = Tokens.Light.accents[name] ?? Tokens.Light.accents[AppSettings.defaultAccent]!
        func part(_ shift: UInt32) -> Double { Double((value >> shift) & 0xFF) / 255 }
        let luminance = 0.2126 * part(16) + 0.7152 * part(8) + 0.0722 * part(0)
        return luminance > 0.6 ? .black : .white
    }

    static func color(for state: JobState, accent: Color) -> Color {
        switch state {
        case .succeeded: success
        case .failed, .timedOut, .lost: failure
        case .queued: waiting
        case .running, .assigned: accent
        default: paused
        }
    }

    /// A colour from its two token values, switching with the appearance it is drawn in.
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

extension EnvironmentValues {
    /// The accent the user chose, for what is computing and for selections.
    @Entry var accent: Color = Palette.accent(AppSettings.defaultAccent)
    /// Text on the accent.
    @Entry var onAccent: Color = Palette.onAccent(AppSettings.defaultAccent)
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
