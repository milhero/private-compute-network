import PCNKit
import SwiftUI

/// The jobs page without a job: what finished last, and which devices would take the next one.
/// Without the hub it says why nothing is known instead.
struct EmptyState: View {
    let now: Date
    @Environment(NetworkModel.self) private var model
    @Environment(WindowState.self) private var window
    @Environment(\.texts) private var texts
    @Environment(\.accent) private var accent
    @Environment(\.fontScale) private var scale

    /// "No active jobs" only when the hub could say so.
    private var known: Bool { model.connection == .connected && model.hubReachable }

    var body: some View {
        VStack(spacing: 0) {
            Image(systemName: known ? "square.stack.3d.up" : "wifi.exclamationmark")
                .scaled(28)
                .foregroundStyle(Palette.secondaryText)
                .frame(width: 76, height: 76)
                .background(Palette.card, in: RoundedRectangle(cornerRadius: 22, style: .continuous))
                .padding(.bottom, 20)
                .accessibilityHidden(true)
            Text(known ? texts[.nothingRunning] : texts.headerTitle(connection: model.connection, state: model.menuBarState))
                .scaled(18, .semibold)
                .foregroundStyle(Palette.text)
            Text(known ? texts.jobsNone(model.jobs, now: now) : unknown)
                .scaled(13)
                .foregroundStyle(Palette.secondaryText)
                .multilineTextAlignment(.center)
                .frame(maxWidth: 460)
                .fixedSize(horizontal: false, vertical: true)
                .padding(.top, 6)
            if known {
                HStack(spacing: 8) {
                    // More than a handful would not fit in a row; the sidebar has them all.
                    ForEach(devices.prefix(4)) { chip($0) }
                }
                .padding(.top, 22)
                if !model.jobs.isEmpty {
                    Button { window.go(.history) } label: { Label(texts[.openHistory], systemImage: "clock.arrow.circlepath") }
                        .buttonStyle(ShapeButtonStyle())
                        .padding(.top, 22)
                }
            }
        }
        .frame(maxWidth: .infinity)
    }

    private var unknown: String {
        texts.headerSubtitle(connection: model.connection, state: model.menuBarState, thisMac: model.thisMac, lastHubUpdate: model.lastHubUpdate)
    }

    private var devices: [SidebarDevice] {
        Sidebar.build(devices: model.devices, jobs: model.jobs, thisDevice: model.thisMac?.device, load: .empty, now: now)
            .devices.filter { $0.state != .notSetUp }
    }

    /// A device and whether it would take a job now; a click opens it.
    private func chip(_ device: SidebarDevice) -> some View {
        Button { window.showDevice(device.device.name) } label: {
            HStack(spacing: 7) {
                Dot(color: Palette.color(for: device.state, accent: accent))
                Line(device.device.name, size: 12.5, mono: true)
                Line(Texts.brief(texts.deviceStatus(device.device, jobs: model.jobs, now: now)), size: 12, color: Palette.tertiaryText)
            }
            .fixedSize()
        }
        .buttonStyle(ChipStyle())
    }
}

/// A pill on the page's background, lit under the pointer.
private struct ChipStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        Pill(configuration: configuration)
    }

    private struct Pill: View {
        let configuration: Configuration
        @Environment(\.fontScale) private var scale
        @State private var hovering = false

        var body: some View {
            configuration.label
                .padding(.horizontal, 12)
                .frame(height: 32 * scale)
                .background(configuration.isPressed ? Palette.selection : hovering ? Palette.hover : Palette.card, in: Capsule())
                .contentShape(Capsule())
                .onHover { hovering = $0 }
        }
    }
}
