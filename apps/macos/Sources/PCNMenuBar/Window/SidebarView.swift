import PCNKit
import SwiftUI

/// The pages, every device with what it does and its load, and at the foot the settings and the
/// connection to the hub. A click on a device opens its page, a right click pauses, extends or wakes it.
struct SidebarView: View {
    @Environment(NetworkModel.self) private var model
    @Environment(WindowState.self) private var window
    @Environment(\.openSettings) private var openSettings
    @Environment(\.texts) private var texts

    var body: some View {
        // An offline device says since when, and an exception ends; that moves on once a minute.
        TimelineView(.periodic(from: .now, by: 60)) { context in
            content(Sidebar.build(model.state), now: context.date)
        }
        .padding(EdgeInsets(top: Ui.titleBar + 24, leading: 12, bottom: 14, trailing: 12))
        .frame(width: Ui.sidebarWidth)
        .frame(maxHeight: .infinity, alignment: .top)
        .background(Palette.sidebar)
        .overlay(alignment: .trailing) { Rectangle().fill(Palette.line).frame(width: 1) }
    }

    private func content(_ sidebar: SidebarModel, now: Date) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            VStack(spacing: 2) {
                page(.now, key: "1", symbol: "house", title: .navNow,
                     trailing: sidebar.waiting > 0 ? texts.format(.navWaiting, String(sidebar.waiting)) : nil)
                page(.history, key: "2", symbol: "clock.arrow.circlepath", title: .navHistory)
                page(.statistics, key: "3", symbol: "chart.bar", title: .navStatistics)
            }
            Caption(texts[.devices])
                .padding(EdgeInsets(top: 20, leading: 10, bottom: 6, trailing: 10))
            ScrollView {
                VStack(spacing: 2) {
                    ForEach(sidebar.devices) { DeviceRow(device: $0, now: now) }
                    if sidebar.devices.isEmpty && !connected && model.connection != .starting {
                        // Without the hub there is no list; say so rather than leave an empty space,
                        // and name what is missing: the hub, or the agent in front of it.
                        Wrapping(texts.noDevices(model.state))
                            .padding(.horizontal, 10)
                            .padding(.top, 2)
                    }
                }
            }
            .scrollIndicators(.automatic)
            Spacer(minLength: 0)
            SidebarItem(symbol: "gearshape", title: texts[.settings], selected: false) { openSettings() }
            Marked(mark: hubMark, text: connected ? texts[.footerConnected] : texts.headerTitle(model.state), size: 12)
                .help(model.thisMac?.hub ?? "")
                .padding(EdgeInsets(top: 12, leading: 12, bottom: 0, trailing: 10))
        }
    }

    private func page(_ page: PageKind, key: KeyEquivalent, symbol: String, title: TextKey, trailing: String? = nil) -> some View {
        SidebarItem(symbol: symbol, title: texts[title], trailing: trailing, selected: window.page == page) { window.go(page) }
            .keyboardShortcut(key)
    }

    private var connected: Bool { model.connection == .connected && model.hubReachable }

    private var hubMark: Mark {
        switch model.connection {
        case .connected where model.hubReachable: .done
        case .starting, .notConfigured: .away
        default: .failed
        }
    }
}

/// A row of the sidebar with an icon: the open page has the selection surface and the text color.
private struct SidebarItem: View {
    let symbol: String
    let title: String
    var trailing: String?
    let selected: Bool
    let action: () -> Void
    @Environment(\.fontScale) private var scale

    var body: some View {
        let color = selected ? Palette.text : Palette.secondaryText
        Button { action() } label: {
            HoverRow(vertical: 0, horizontal: 10, pressed: selected) {
                HStack(spacing: 11) {
                    Image(systemName: symbol)
                        .scaled(14)
                        .foregroundStyle(color)
                        .frame(width: 18)
                    Line(title, color: color)
                    Spacer(minLength: 4)
                    if let trailing {
                        Line(trailing, color: Palette.secondaryText)
                            .fixedSize()
                    }
                }
                .frame(height: 34 * scale)
            }
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(selected ? .isSelected : [])
    }
}

/// A device: its state, name and load, and below them what it does.
private struct DeviceRow: View {
    let device: SidebarDevice
    let now: Date
    @Environment(NetworkModel.self) private var model
    @Environment(WindowState.self) private var window
    @Environment(\.texts) private var texts

    /// A device that never reported has nothing to show on a page of its own.
    private var known: Bool { device.state != .notSetUp }

    var body: some View {
        let name = device.device.name
        let open = window.page == .device && window.device == name
        Button { window.showDevice(name) } label: {
            HoverRow(vertical: 7, horizontal: 10, pressed: open) { row }
        }
        .buttonStyle(.plain)
        .disabled(!known)
        .opacity(known ? 1 : 0.55)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(open ? .isSelected : [])
        .contextMenu {
            if known && (device.device.runsJobs || device.device.wakeable) { DeviceMenu(device: device.device, now: now) }
        }
    }

    private var row: some View {
        let status = known ? texts.deviceStatus(device.device, jobs: model.jobs, now: now) : texts[.deviceNotSetUp]
        let until = texts.extensionShort(device.device, now: now)
        return HStack(alignment: .firstTextBaseline, spacing: 8) {
            StateMark(until != nil && device.state != .computing ? .special : Mark(device.state))
                // On the middle of the name's small letters.
                .alignmentGuide(.firstTextBaseline) { $0[VerticalAlignment.center] + 4 }
            VStack(alignment: .leading, spacing: 2) {
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    Line(device.device.name, mono: true)
                    Spacer(minLength: 4)
                    if device.load != nil {
                        Line(texts.loadLabel(device.device.load), size: 12, color: Palette.secondaryText,
                             hover: texts.loadDetail(device.device.load))
                            .fixedSize()
                    }
                }
                // The exception is what the reader looks for, so it takes the line.
                if let until {
                    Line(until, size: 12, color: Palette.attention,
                         hover: [texts.extensionNote(device.device, now: now), status].compactMap(\.self).joined(separator: "\n"))
                } else {
                    Line(Texts.brief(status), size: 12, color: Palette.secondaryText, hover: status)
                }
            }
        }
    }
}
