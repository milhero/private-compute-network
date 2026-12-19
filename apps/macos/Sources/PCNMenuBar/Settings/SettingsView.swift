import PCNKit
import SwiftUI

/// The settings window (⌘,). It grows into the full set of tabs; for now it holds what the
/// menu bar view had: notices, opening at login, which icons show, and the device to wake.
struct SettingsView: View {
    @Environment(NetworkModel.self) private var model
    @Environment(JobNotifier.self) private var notifier
    @Environment(LoginItem.self) private var loginItem
    @Environment(\.texts) private var texts
    @Environment(SettingsStore.self) private var store

    var body: some View {
        @Bindable var store = store
        Form {
            Section(texts[.settingsGeneral]) {
                Toggle(isOn: Binding(get: { loginItem.isEnabled }, set: { loginItem.set($0) })) {
                    labelled(texts[.openAtSignIn], loginDetail)
                }
                .disabled(!loginItem.isAvailable)
                Toggle(texts[.macShowInMenuBar], isOn: icon(.menuBar))
                Toggle(texts[.macShowInDock], isOn: icon(.dock))
            }

            Section(texts[.settingsNotifications]) {
                Toggle(isOn: $store.settings.notifyOnFail) {
                    labelled(texts[.notifyOnFail], notificationDetail)
                }
                Toggle(texts[.notifyOnFinish], isOn: $store.settings.notifyOnFinish)
            }
            .disabled(!notifier.isAvailable)
            .onChange(of: wantsNotices) { _, on in
                if on { notifier.requestPermission() }
            }

            if model.wakeCandidates.count > 1 {
                Section(texts[.settingsNetwork]) {
                    Picker(texts[.deviceToWake], selection: wakeTarget) {
                        ForEach(model.wakeCandidates) { device in
                            Text(device.name).tag(device.name)
                        }
                    }
                }
            }

            if let me = model.thisMac {
                Section {
                    Text(texts.agentInfo(me))
                        .foregroundStyle(.secondary)
                        .monospacedDigit()
                }
            }
        }
        .formStyle(.grouped)
        .frame(width: 460)
        .fixedSize(horizontal: false, vertical: true)
        .onAppear { loginItem.refresh() }
    }

    private func labelled(_ title: String, _ detail: String?) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(title)
            if let detail {
                Text(detail)
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
        }
    }

    /// Turning off the last icon turns the other on, so the app can always be reached.
    private func icon(_ icon: AppSettings.Icon) -> Binding<Bool> {
        Binding(
            get: { icon == .menuBar ? store.settings.showInMenuBar : store.settings.showInDock },
            set: { store.setIcon(icon, on: $0) }
        )
    }

    private var wantsNotices: Bool { store.settings.notifyOnFail || store.settings.notifyOnFinish }

    /// The picker shows the device that is actually used while nothing was chosen.
    private var wakeTarget: Binding<String> {
        Binding(
            get: { model.wakeTarget(preferred: store.settings.wakeTarget)?.name ?? "" },
            set: { store.settings.wakeTarget = $0.isEmpty ? nil : $0 }
        )
    }

    private var notificationDetail: String? {
        if !notifier.isAvailable { return texts[.macLoginOnlyInApp] }
        if notifier.isDenied && wantsNotices { return texts[.notificationsOff] }
        return nil
    }

    private var loginDetail: String? {
        if !loginItem.isAvailable { return texts[.macLoginOnlyInApp] }
        if loginItem.needsApproval { return texts[.macLoginNeedsApproval] }
        return nil
    }
}
