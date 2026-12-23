import PCNKit
import SwiftUI

/// Navigation, the devices with their state and load of the last hour, and the connection to
/// the hub at the foot. A click on a device offers to pause, resume or wake it.
struct SidebarView: View {
    @Environment(NetworkModel.self) private var model
    @Environment(PageData.self) private var data
    @Environment(WindowState.self) private var window
    @Environment(\.texts) private var texts
    @Environment(\.accent) private var accent
    @State private var load = LoadHistory.empty

    var body: some View {
        // An offline device says since when; that text moves on once a minute.
        TimelineView(.periodic(from: .now, by: 60)) { context in
            content(Sidebar.build(devices: model.devices, jobs: model.jobs, thisDevice: model.thisMac?.device,
                                  load: load, now: context.date), now: context.date)
        }
        .padding(EdgeInsets(top: Ui.titleBar + 24, leading: 12, bottom: 14, trailing: 12))
        .frame(width: Ui.sidebarWidth)
        .frame(maxHeight: .infinity, alignment: .top)
        .background(Palette.sidebar)
        .overlay(alignment: .trailing) { Rectangle().fill(Palette.line).frame(width: 1) }
        .task(id: data.revision) {
            // The curves are read again every half minute while the window is open.
            while !Task.isCancelled {
                if let history = try? await data.load() { load = history }
                try? await Task.sleep(for: .seconds(30))
            }
        }
    }

    private func content(_ sidebar: SidebarModel, now: Date) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            VStack(spacing: 2) {
                NavItem(page: .overview, key: "1", symbol: "house", title: texts[.navOverview])
                NavItem(page: .jobs, key: "2", symbol: "square.stack.3d.up", title: texts[.jobs], badge: sidebar.waiting)
                NavItem(page: .history, key: "3", symbol: "clock.arrow.circlepath", title: texts[.navHistory])
                NavItem(page: .projects, key: "4", symbol: "folder", title: texts[.navProjects])
                NavItem(page: .statistics, key: "5", symbol: "chart.bar", title: texts[.navStatistics])
            }
            Caption(texts[.devices])
                .padding(EdgeInsets(top: 18, leading: 10, bottom: 6, trailing: 10))
            ScrollView {
                VStack(spacing: 2) {
                    ForEach(sidebar.devices) { device in
                        DeviceRow(device: device, now: now)
                    }
                    if sidebar.devices.isEmpty && !connected && model.connection != .starting {
                        // Without the hub there is no list; say so rather than leave an empty space,
                        // and name what is missing: the hub, or the agent in front of it.
                        Wrapping(texts[model.connection == .connected ? .devicesWithoutHub : .devicesWithoutAgent], size: 12)
                            .padding(.horizontal, 10)
                            .padding(.top, 2)
                    }
                }
            }
            .scrollIndicators(.automatic)
            Spacer(minLength: 0)
            footer
        }
    }

    private var connected: Bool { model.connection == .connected && model.hubReachable }

    private var footer: some View {
        HStack(spacing: 8) {
            Dot(color: connected ? Palette.success : model.connection == .starting ? Palette.paused : Palette.failure)
            Line(connected ? texts[.footerConnected] : texts.headerTitle(connection: model.connection, state: model.menuBarState),
                 size: 12, color: Palette.secondaryText, hover: model.thisMac?.hub)
        }
        .padding(EdgeInsets(top: 10, leading: 10, bottom: 0, trailing: 10))
    }
}

/// A page in the sidebar: the open one has the selection surface and its icon in the accent.
private struct NavItem: View {
    let page: PageKind
    /// With ⌘, opens the page.
    let key: KeyEquivalent
    let symbol: String
    let title: String
    var badge = 0
    @Environment(WindowState.self) private var window
    @Environment(\.accent) private var accent
    @Environment(\.fontScale) private var scale
    @Environment(\.texts) private var texts
    @State private var hovering = false

    var body: some View {
        let selected = window.page == page
        Button { window.go(page) } label: {
            HStack(spacing: 11) {
                Image(systemName: symbol)
                    .scaled(14)
                    .foregroundStyle(selected ? accent : Palette.secondaryText)
                    .frame(width: 18)
                Line(title, size: 13.5, color: selected ? Palette.text : Palette.secondaryText)
                Spacer(minLength: 4)
                if badge > 0 {
                    Text(badge.formatted(.number.locale(texts.locale)))
                        .scaled(11.5)
                        .foregroundStyle(Palette.secondaryText)
                        .padding(.horizontal, 6)
                        .frame(minWidth: 18, minHeight: 18)
                        .background(Palette.selection, in: Capsule())
                }
            }
            .padding(.horizontal, 10)
            .frame(height: 34 * scale)
            .contentShape(Rectangle())
            .background(selected ? Palette.selection : hovering ? Palette.hover : .clear,
                        in: RoundedRectangle(cornerRadius: Ui.controlRadius, style: .continuous))
        }
        .buttonStyle(.plain)
        .keyboardShortcut(key)
        .onHover { hovering = $0 }
        .accessibilityAddTraits(selected ? .isSelected : [])
    }
}

/// A device: its state, name and load, what it does and its load over the last hour.
private struct DeviceRow: View {
    let device: SidebarDevice
    let now: Date
    @Environment(NetworkModel.self) private var model
    @Environment(WindowState.self) private var window
    @Environment(\.texts) private var texts
    @Environment(\.accent) private var accent

    private var notSetUp: Bool { device.state == .notSetUp }

    var body: some View {
        HoverRow(vertical: 7, horizontal: 10) {
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 8) {
                    Dot(color: Palette.color(for: device.state, accent: accent))
                    Line(device.device.name, size: 12.5, weight: .medium, mono: true)
                    Spacer(minLength: 4)
                    if device.load != nil {
                        Text(texts.loadLabel(device.device.load)).scaled(12).foregroundStyle(Palette.secondaryText)
                    }
                }
                HStack(spacing: 8) {
                    Line(Texts.brief(status), size: 12, color: Palette.tertiaryText)
                    Spacer(minLength: 4)
                    // Without a curve, as for a device that has been off for an hour, the line gets its room.
                    if device.curve.contains(where: { $0 != nil }) {
                        Sparkline(points: device.curve, color: Palette.device(device.device.color, device: device.device.name))
                    }
                }
                .padding(.leading, 15)
            }
        }
        .opacity(notSetUp ? 0.55 : 1)
        .accessibilityElement(children: .combine)
        // A left click opens the same menu: a row that lights up should do something.
        .overlay {
            if !notSetUp {
                Menu { menu } label: { Color.clear.contentShape(Rectangle()) }
                    .menuStyle(.button)
                    .buttonStyle(.plain)
                    .menuIndicator(.hidden)
                    .accessibilityLabel(device.device.name)
            }
        }
        .contextMenu { if !notSetUp { menu } }
        .help(device.load == nil ? status : status + "\n" + texts.loadDetail(device.device.load))
    }

    private var status: String {
        notSetUp ? texts[.deviceNotSetUp] : texts.deviceStatus(device.device, jobs: model.jobs, now: now)
    }

    /// Pause or resume; for a sleeping device that can be woken, Wake up.
    @ViewBuilder private var menu: some View {
        let d = device.device
        if !d.online && d.wakeable && !model.wakeUnavailable {
            Button(texts[.wakeDevice], systemImage: "power") {
                Task { await model.wake(d.name) }
            }
            Divider()
        }
        if d.paused.isPaused {
            Button(texts[.resumeDevice], systemImage: "play") { pause(.off) }
        } else {
            Menu(texts[.pauseDevice]) {
                Button(texts[.pauseNow]) { pause(.now) }
                Button(texts[.pauseAfterJob]) { pause(.afterJob) }
            }
        }
    }

    private func pause(_ mode: PauseMode) {
        let name = device.device.name
        Task {
            do {
                try await model.pause(device: name, mode: mode)
            } catch {
                window.problem = texts.loadProblem(error)
            }
        }
    }
}
