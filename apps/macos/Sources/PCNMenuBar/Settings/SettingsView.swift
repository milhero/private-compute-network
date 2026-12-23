import AppKit
import PCNKit
import SwiftUI

/// The settings window (⌘,), with its tabs in the toolbar as on every Mac. App settings are kept
/// on this Mac; this Mac's limits go to the agent when a control is let go, and a refusal puts the
/// control back with the agent's reason below it; device colors and automatic waking go to the hub
/// and apply on every device.
struct SettingsView: View {
    @Environment(\.texts) private var texts
    @State private var tab: SettingsTab = AppLaunch.settingsTab ?? .general

    var body: some View {
        TabView(selection: $tab) {
            GeneralTab()
                .tabItem { Label(texts[.settingsGeneral], systemImage: "gearshape") }
                .tag(SettingsTab.general)
            AppearanceTab()
                .tabItem { Label(texts[.settingsAppearance], systemImage: "paintpalette") }
                .tag(SettingsTab.appearance)
            ThisMacTab()
                .tabItem { Label(texts[.settingsThisPc], systemImage: "laptopcomputer") }
                .tag(SettingsTab.thisMac)
            NotificationsTab()
                .tabItem { Label(texts[.settingsNotifications], systemImage: "bell.badge") }
                .tag(SettingsTab.notifications)
            NetworkTab()
                .tabItem { Label(texts[.settingsNetwork], systemImage: "network") }
                .tag(SettingsTab.network)
            AboutTab()
                .tabItem { Label(texts[.settingsAbout], systemImage: "info.circle") }
                .tag(SettingsTab.about)
        }
        .frame(width: 620)
    }
}

enum SettingsTab: String, Hashable {
    case general, appearance, thisMac, notifications, network, about
}

/// A tab's form: grouped as in System Settings, as tall as its content.
private struct TabForm<Content: View>: View {
    @ViewBuilder var content: Content

    var body: some View {
        Form { content }
            .formStyle(.grouped)
            .scrollDisabled(true)
            .fixedSize(horizontal: false, vertical: true)
    }
}

// MARK: General

private struct GeneralTab: View {
    @Environment(\.texts) private var texts
    @Environment(SettingsStore.self) private var store
    @Environment(LoginItem.self) private var loginItem
    @State private var loginFailed = false

    var body: some View {
        @Bindable var store = store
        TabForm {
            Section {
                Picker(texts[.language], selection: $store.settings.language) {
                    Text(texts[.languageSystem]).tag(AppLanguage.system)
                    Text(texts[.languageDe]).tag(AppLanguage.de)
                    Text(texts[.languageEn]).tag(AppLanguage.en)
                }
                Picker(texts[.formats], selection: $store.settings.formats) {
                    Text(texts[.formatsLanguage]).tag(FormatSource.language)
                    Text(texts[.formatsSystem]).tag(FormatSource.system)
                }
            }
            Section {
                SettingRow(title: texts[.openAtSignIn], detail: loginDetail,
                           problem: loginFailed ? texts[.startWithWindowsFailed] : nil) {
                    Toggle(texts[.openAtSignIn], isOn: login)
                        .labelsHidden()
                        .toggleStyle(.switch)
                        .disabled(!loginItem.isAvailable)
                }
                Toggle(texts[.macShowInMenuBar], isOn: icon(.menuBar))
                    .toggleStyle(.switch)
                Toggle(texts[.macShowInDock], isOn: icon(.dock))
                    .toggleStyle(.switch)
            }
        }
        .onAppear { loginItem.refresh() }
    }

    /// macOS may refuse; the switch then shows the real state and says so below.
    private var login: Binding<Bool> {
        Binding(get: { loginItem.isEnabled }, set: { on in
            loginItem.set(on)
            loginFailed = loginItem.isEnabled != on
        })
    }

    /// Turning off the last icon turns the other on, so the app can always be reached.
    private func icon(_ icon: AppSettings.Icon) -> Binding<Bool> {
        Binding(
            get: { icon == .menuBar ? store.settings.showInMenuBar : store.settings.showInDock },
            set: { store.setIcon(icon, on: $0) }
        )
    }

    private var loginDetail: String? {
        if !loginItem.isAvailable { return texts[.macLoginOnlyInApp] }
        if loginItem.needsApproval { return texts[.macLoginNeedsApproval] }
        return texts[.openAtSignInDetail]
    }
}

// MARK: Appearance

private struct AppearanceTab: View {
    @Environment(\.texts) private var texts
    @Environment(SettingsStore.self) private var store
    @Environment(NetworkModel.self) private var model

    var body: some View {
        @Bindable var store = store
        TabForm {
            Section {
                Picker(texts[.theme], selection: $store.settings.theme) {
                    Text(texts[.themeSystem]).tag(AppTheme.system)
                    Text(texts[.themeLight]).tag(AppTheme.light)
                    Text(texts[.themeDark]).tag(AppTheme.dark)
                }
                .pickerStyle(.segmented)
                SettingRow(title: texts[.accent], detail: texts.colorName(store.settings.accent)) {
                    HStack(spacing: 8) {
                        ForEach(Tokens.accentNames, id: \.self) { name in
                            Swatch(name: name, chosen: name == store.settings.accent) { store.settings.accent = name }
                        }
                    }
                }
                Picker(texts[.fontSize], selection: $store.settings.fontSize) {
                    Text(texts[.fontSizeSmall]).tag(FontSize.small)
                    Text(texts[.fontSizeNormal]).tag(FontSize.normal)
                    Text(texts[.fontSizeLarge]).tag(FontSize.large)
                }
                .pickerStyle(.segmented)
            }
            if !model.devices.isEmpty {
                Section {
                    ForEach(model.sortedDevices) { device in
                        DeviceColorRow(device: device)
                    }
                } header: {
                    Text(texts[.deviceColors])
                } footer: {
                    Text(texts[.deviceColorsNote])
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
            }
        }
    }
}

/// One accent to pick: its color, a check when chosen, its name on hover and for VoiceOver.
private struct Swatch: View {
    let name: String
    let chosen: Bool
    let choose: () -> Void
    @Environment(\.texts) private var texts

    var body: some View {
        Button(action: choose) {
            Circle()
                .fill(Palette.accent(name))
                .frame(width: 22, height: 22)
                .overlay {
                    if chosen {
                        Image(systemName: "checkmark")
                            .font(.system(size: 10, weight: .bold))
                            .foregroundStyle(Palette.onAccent(name))
                    }
                }
                .overlay(Circle().strokeBorder(chosen ? Palette.text : Palette.line, lineWidth: chosen ? 2 : 1))
        }
        .buttonStyle(.plain)
        .help(texts.colorName(name))
        .accessibilityLabel(texts.colorName(name))
        .accessibilityAddTraits(chosen ? .isSelected : [])
    }
}

/// A device's color, kept by the hub. While it is sent the new color shows; a refusal puts the
/// old one back and says why.
private struct DeviceColorRow: View {
    let device: Device
    @Environment(\.texts) private var texts
    @Environment(NetworkModel.self) private var model
    @Environment(PageData.self) private var data
    @State private var sending: String?
    @State private var problem: String?

    var body: some View {
        SettingRow(title: device.name, mono: true, problem: problem) {
            HStack(spacing: 6) {
                ColorDot(color: Palette.device(shown, device: device.name))
                Picker(device.name, selection: color) {
                    ForEach(Tokens.deviceNames, id: \.self) { name in
                        Text(texts.colorName(name)).tag(name)
                    }
                }
                .labelsHidden()
                .fixedSize()
            }
        }
    }

    private var shown: String {
        sending ?? device.color.flatMap { Tokens.deviceNames.contains($0) ? $0 : nil } ?? Palette.stableDeviceColor(device.name)
    }

    private var color: Binding<String> {
        Binding(get: { shown }, set: { name in
            guard name != shown else { return }
            sending = name
            problem = nil
            Task {
                do {
                    try await data.backend.setColor(device: device.name, color: name)
                    data.invalidate()
                    await model.refresh()
                } catch {
                    problem = texts.settingRefused(error, field: "color")
                }
                sending = nil
            }
        })
    }
}

// MARK: This Mac

private struct ThisMacTab: View {
    @Environment(\.texts) private var texts
    @Environment(NetworkModel.self) private var model
    @Environment(DeviceSettings.self) private var device
    @State private var askPause = false

    var body: some View {
        TabForm {
            Section {
                SettingRow(title: texts[.computeForNetwork], detail: computeDetail) {
                    Toggle(texts[.computeForNetwork], isOn: compute)
                        .labelsHidden()
                        .toggleStyle(.switch)
                        .disabled(model.connection != .connected || model.thisMac == nil)
                }
                LabeledContent(texts[.deviceName]) {
                    if let name = model.thisMac?.device {
                        Text(name)
                            .font(.system(.body, design: .monospaced))
                            .textSelection(.enabled)
                    } else {
                        Text(texts[.unknown])
                    }
                }
            }
            if let settings = device.settings {
                AgentSections(settings: settings)
            } else if let error = device.loadError {
                Section {
                    Text(texts.format(.settingsUnavailable, texts.loadProblem(error)))
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
        }
        .task { await device.load() }
        .confirmationDialog(texts[.pauseAskTitle], isPresented: $askPause, titleVisibility: .visible) {
            Button(texts[.pauseNow]) { Task { await model.setPause(.now) } }
            Button(texts[.pauseAfterJob]) { Task { await model.setPause(.afterJob) } }
            Button(texts[.cancel], role: .cancel) {}
        } message: {
            Text(texts[.pauseAskBody])
        }
    }

    private var paused: PauseMode { model.thisMac?.paused ?? .off }

    private var computeDetail: String {
        switch paused {
        case .now: texts[.computeForNetworkPaused]
        case .afterJob: texts[.computeForNetworkAfterJob]
        case .off: texts[.computeForNetworkOn]
        }
    }

    /// Pausing while a job runs here asks: now, or after the job.
    private var compute: Binding<Bool> {
        Binding(get: { !paused.isPaused }, set: { on in
            if on {
                Task { await model.setPause(.off) }
            } else if model.thisMac?.running.isEmpty == false {
                askPause = true
            } else {
                Task { await model.setPause(.now) }
            }
        })
    }
}

/// What the agent keeps for this Mac: the mode while someone works here, the limits and the cache.
private struct AgentSections: View {
    let settings: LocalSettings
    @Environment(\.texts) private var texts
    @Environment(DeviceSettings.self) private var device
    @State private var cacheNote: String?
    @State private var cacheProblem: String?
    @State private var clearing = false

    var body: some View {
        if !settings.modes.isEmpty {
            Section(texts[.whileActive]) {
                ModePicker(settings: settings)
            }
        }
        Section(texts[.limits]) {
            AgentSlider(title: texts[.limitCpus], range: DeviceSliders.cpus(settings), stored: DeviceSliders.cpuValue(settings),
                        revision: device.revision, problem: problem("limits.cpus"),
                        detail: { texts.ofCores($0, of: settings.hardware.cpus) },
                        commit: { value in send(LocalSettingsUpdate(cpus: Double(value)), "limits.cpus") })
            AgentSlider(title: texts[.limitMemory], range: DeviceSliders.memoryGiB(settings), stored: DeviceSliders.memoryValue(settings),
                        revision: device.revision, problem: problem("limits.memory"),
                        detail: { texts.ofMemory(DeviceSliders.bytes($0), of: settings.hardware.memory) },
                        commit: { value in send(LocalSettingsUpdate(memory: DeviceSliders.bytes(value)), "limits.memory") })
            if settings.hardware.gpu {
                SettingRow(title: texts[.useGpu], problem: problem("limits.gpu")) {
                    Toggle(texts[.useGpu], isOn: gpu)
                        .labelsHidden()
                        .toggleStyle(.switch)
                }
            }
        }
        Section {
            AgentSlider(title: texts[.cacheLimit], range: DeviceSliders.cacheGiB(settings), stored: DeviceSliders.cacheValue(settings),
                        revision: device.revision, problem: problem("cache_limit"),
                        detail: cacheDetail,
                        commit: { value in send(LocalSettingsUpdate(cacheLimit: DeviceSliders.bytes(value)), "cache_limit") })
            SettingRow(title: texts.format(.cacheUsed, texts.bytes(settings.hardware.cacheUsed)),
                       problem: cacheProblem, note: cacheNote) {
                Button(texts[.cacheClear]) { clear() }
                    .disabled(clearing)
            }
        }
    }

    private func problem(_ field: String) -> String? {
        device.problem(field).map { texts.settingRefused($0, field: field) }
    }

    private func send(_ update: LocalSettingsUpdate, _ field: String) {
        Task { await device.send(update, field: field) }
    }

    private var gpu: Binding<Bool> {
        Binding(get: { settings.limits.gpu }, set: { on in send(LocalSettingsUpdate(gpu: on), "limits.gpu") })
    }

    /// "20 GB of 180 GB": the limit against what the disk could give the cache.
    private func cacheDetail(_ limit: Int) -> String {
        let room = ByteCount(settings.hardware.diskFree.bytes + settings.hardware.cacheUsed.bytes)
        return texts.format(.ofMemory, texts.bytes(DeviceSliders.bytes(limit)), texts.bytes(room))
    }

    private func clear() {
        clearing = true
        cacheNote = nil
        cacheProblem = nil
        Task {
            switch await device.clearCache() {
            case .freed(let freed): cacheNote = texts.format(.cacheCleared, texts.bytes(freed))
            case .busy: cacheProblem = texts[.cacheBusy]
            case .failed(let error): cacheProblem = texts.settingRefused(error, field: "cache_limit")
            }
            clearing = false
        }
    }
}

/// The modes the agent offers here, each with what it means. The choice goes back to the agent's
/// mode when the agent refuses it.
private struct ModePicker: View {
    let settings: LocalSettings
    @Environment(\.texts) private var texts
    @Environment(DeviceSettings.self) private var device
    @State private var draft: WhileActive = .full

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Picker(texts[.whileActive], selection: choice) {
                ForEach(settings.modes, id: \.self) { mode in
                    VStack(alignment: .leading, spacing: 2) {
                        Text(texts.modeName(mode))
                        Text(texts.modeDetail(mode))
                            .font(.caption)
                            .foregroundStyle(.secondary)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                    .padding(.vertical, 3)
                    .tag(mode)
                }
            }
            .pickerStyle(.radioGroup)
            .labelsHidden()
            if let error = device.problem("while_active") {
                Text(texts.settingRefused(error, field: "while_active"))
                    .font(.caption)
                    .foregroundStyle(Palette.failure)
            }
        }
        .onAppear { draft = settings.whileActive }
        .onChange(of: device.revision) { draft = device.settings?.whileActive ?? draft }
    }

    private var choice: Binding<WhileActive> {
        Binding(get: { draft }, set: { mode in
            guard mode != draft else { return }
            draft = mode
            Task { await device.send(LocalSettingsUpdate(whileActive: mode), field: "while_active") }
        })
    }
}

// MARK: Notifications

private struct NotificationsTab: View {
    @Environment(\.texts) private var texts
    @Environment(SettingsStore.self) private var store
    @Environment(JobNotifier.self) private var notifier

    var body: some View {
        @Bindable var store = store
        TabForm {
            Section {
                Toggle(texts[.notifyOnFail], isOn: $store.settings.notifyOnFail)
                    .toggleStyle(.switch)
                Toggle(texts[.notifyOnFinish], isOn: $store.settings.notifyOnFinish)
                    .toggleStyle(.switch)
            } footer: {
                if let detail {
                    Text(detail)
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
            }
            .disabled(!notifier.isAvailable)
        }
        .onChange(of: wantsNotices) { _, on in
            if on { notifier.requestPermission() }
        }
    }

    private var wantsNotices: Bool { store.settings.notifyOnFail || store.settings.notifyOnFinish }

    private var detail: String? {
        if !notifier.isAvailable { return texts[.macLoginOnlyInApp] }
        if notifier.isDenied && wantsNotices { return texts[.notificationsOff] }
        return nil
    }
}

// MARK: Network

private struct NetworkTab: View {
    @Environment(\.texts) private var texts
    @Environment(NetworkModel.self) private var model
    @Environment(SettingsStore.self) private var store

    var body: some View {
        TimelineView(.periodic(from: .now, by: 60)) { context in
            TabForm {
                hub(now: context.date)
                if !model.devices.isEmpty {
                    Section(texts[.devices]) {
                        DeviceTable(devices: model.sortedDevices, now: context.date)
                    }
                }
                if !wakeable.isEmpty {
                    Section(texts[.wakeGroup]) {
                        Picker(texts[.deviceToWake], selection: wakeTarget) {
                            Text(texts[.wakeTargetNone]).tag("")
                            ForEach(wakeable) { device in
                                Text(device.name).tag(device.name)
                            }
                        }
                        ForEach(wakeable) { device in
                            AutoWakeRow(device: device)
                        }
                    }
                }
                Section {
                    SettingRow(title: texts[.manageDevices], detail: texts[.manageDevicesLater]) {
                        HStack(spacing: 8) {
                            Button(texts[.addDevice]) {}
                            Button(texts[.signOutDevice]) {}
                        }
                        .disabled(true)
                    }
                }
            }
        }
    }

    @ViewBuilder private func hub(now: Date) -> some View {
        let connected = model.hubReachable
        Section(texts[.hub]) {
            LabeledContent(texts[.hubStatus]) {
                HStack(spacing: 6) {
                    ColorDot(color: connected ? Palette.success : Palette.failure)
                    Text(connected ? texts[.hubConnected] : texts[.hubNotConnected])
                }
            }
            LabeledContent(texts[.hubAddress]) {
                Text(model.thisMac?.hub ?? texts[.unknown])
                    .font(.system(.body, design: .monospaced))
                    .textSelection(.enabled)
            }
            if connected, let since = model.thisMac?.connectedSince {
                LabeledContent(texts[.hubSince]) {
                    Text(texts.dateAndTime(since) + Texts.separator + texts.ago(since, now: now))
                        .monospacedDigit()
                }
            }
        }
    }

    private var wakeable: [Device] { model.sortedDevices.filter(\.wakeable) }

    private var wakeTarget: Binding<String> {
        Binding(
            get: { store.settings.wakeTarget.flatMap { name in wakeable.contains { $0.name == name } ? name : nil } ?? "" },
            set: { store.settings.wakeTarget = $0.isEmpty ? nil : $0 }
        )
    }
}

/// The devices of the network: name, role, agent version and when it was last seen.
private struct DeviceTable: View {
    let devices: [Device]
    let now: Date
    @Environment(\.texts) private var texts

    private static let weights: [CGFloat] = [1.4, 1.6, 1, 1.2]

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            WeightedColumns(weights: Self.weights) {
                header(texts[.columnDevice])
                header(texts[.columnRole])
                header(texts[.columnVersion])
                header(texts[.columnLastSeen])
            }
            ForEach(devices) { device in
                WeightedColumns(weights: Self.weights) {
                    HStack(spacing: 6) {
                        ColorDot(color: Palette.device(device.color, device: device.name))
                        Text(device.name)
                            .font(.system(.body, design: .monospaced))
                            .lineLimit(1)
                            .truncationMode(.tail)
                            .help(device.name)
                    }
                    cell(device.roles.isEmpty ? "–" : device.roles.joined(separator: ", "))
                    cell(device.version.map(Texts.version) ?? "–")
                    cell(seen(device))
                }
            }
        }
    }

    private func cell(_ text: String) -> some View {
        Text(text)
            .foregroundStyle(.secondary)
            .monospacedDigit()
            .lineLimit(1)
            .truncationMode(.tail)
            .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func header(_ title: String) -> some View {
        Text(title).font(.caption.weight(.medium)).foregroundStyle(.secondary)
            .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func seen(_ device: Device) -> String {
        if device.online { return texts[.online] }
        return device.lastSeen.map { texts.ago($0, now: now) } ?? "–"
    }
}

/// Whether the hub wakes a device by itself when a job waits for it.
private struct AutoWakeRow: View {
    let device: Device
    @Environment(\.texts) private var texts
    @Environment(NetworkModel.self) private var model
    @Environment(PageData.self) private var data
    @State private var sending: Bool?
    @State private var problem: String?

    var body: some View {
        SettingRow(title: texts.format(.autoWake, device.name), problem: problem) {
            Toggle(texts.format(.autoWake, device.name), isOn: on)
                .labelsHidden()
                .toggleStyle(.switch)
        }
    }

    private var on: Binding<Bool> {
        Binding(get: { sending ?? device.autoWake }, set: { value in
            sending = value
            problem = nil
            Task {
                do {
                    try await data.backend.setAutoWake(device: device.name, enabled: value)
                    await model.refresh()
                } catch {
                    problem = texts.settingRefused(error, field: "auto")
                }
                sending = nil
            }
        })
    }
}

// MARK: About

private struct AboutTab: View {
    @Environment(\.texts) private var texts
    @Environment(NetworkModel.self) private var model

    var body: some View {
        TabForm {
            Section {
                LabeledContent(texts[.appVersion]) {
                    Text(appVersion).font(.system(.body, design: .monospaced)).textSelection(.enabled)
                }
                LabeledContent(texts[.agentVersionLabel]) {
                    Text(model.thisMac?.agentVersion.map(Texts.version) ?? texts[.unknown])
                        .font(.system(.body, design: .monospaced))
                        .textSelection(.enabled)
                }
                SettingRow(title: texts[.logs]) {
                    Button(texts[.openFolder], systemImage: "folder", action: openLogs)
                        .help(AppLinks.agentLog.deletingLastPathComponent().path)
                }
                SettingRow(title: texts[.help]) {
                    Link(texts[.helpDetail], destination: AppLinks.help)
                }
            }
        }
    }

    private var appVersion: String {
        // The bundle's own version is a bare number; build.sh adds the one that also names the commit.
        (Bundle.main.object(forInfoDictionaryKey: "PCNVersion") as? String).map(Texts.version) ?? "–"
    }

    /// Shows the agent's log in Finder, or its folder while there is no log yet.
    private func openLogs() {
        let log = AppLinks.agentLog
        if FileManager.default.fileExists(atPath: log.path) {
            NSWorkspace.shared.activateFileViewerSelecting([log])
        } else {
            NSWorkspace.shared.open(log.deletingLastPathComponent())
        }
    }
}
