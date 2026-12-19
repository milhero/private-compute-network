import PCNKit
import SwiftUI

/// Settings (folded away by default) and Quit, styled like the last items of a system menu.
struct FooterView: View {
    @Environment(\.texts) private var texts
    @State private var showsSettings = false

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Button {
                withAnimation(.snappy(duration: 0.2)) { showsSettings.toggle() }
            } label: {
                HStack {
                    Text(texts[.settings])
                        .font(.system(size: 13))
                    Spacer()
                    Image(systemName: "chevron.right")
                        .font(.system(size: 10, weight: .semibold))
                        .foregroundStyle(.tertiary)
                        .rotationEffect(.degrees(showsSettings ? 90 : 0))
                }
            }
            .buttonStyle(MenuRowStyle())

            if showsSettings {
                SettingsView()
                    .transition(.opacity)
                GroupDivider()
            }

            Button {
                NSApplication.shared.terminate(nil)
            } label: {
                HStack {
                    Text(texts[.quit])
                        .font(.system(size: 13))
                    Spacer()
                    Text(verbatim: "⌘Q")
                        .font(.system(size: 12))
                        .foregroundStyle(.tertiary)
                }
            }
            .buttonStyle(MenuRowStyle())
            .keyboardShortcut("q")
        }
        .padding(.bottom, 6)
    }
}

private struct SettingsView: View {
    @Environment(NetworkModel.self) private var model
    @Environment(JobNotifier.self) private var notifier
    @Environment(LoginItem.self) private var loginItem
    @Environment(\.texts) private var texts
    @Environment(SettingsStore.self) private var store

    var body: some View {
        @Bindable var store = store
        VStack(alignment: .leading, spacing: 10) {
            SettingRow(title: texts[.notifyOnFail], detail: notificationDetail) {
                Toggle(texts[.notifyOnFail], isOn: $store.settings.notifyOnFail)
                    .disabled(!notifier.isAvailable)
            }
            SettingRow(title: texts[.notifyOnFinish], detail: nil) {
                Toggle(texts[.notifyOnFinish], isOn: $store.settings.notifyOnFinish)
                    .disabled(!notifier.isAvailable)
            }
            .onChange(of: wantsNotices) { _, on in
                if on { notifier.requestPermission() }
            }

            SettingRow(title: texts[.openAtSignIn], detail: loginDetail) {
                Toggle(texts[.openAtSignIn], isOn: Binding(get: { loginItem.isEnabled }, set: { loginItem.set($0) }))
                    .disabled(!loginItem.isAvailable)
            }

            if model.wakeCandidates.count > 1 {
                SettingRow(title: texts[.deviceToWake], detail: nil) {
                    Picker(texts[.deviceToWake], selection: wakeTarget) {
                        ForEach(model.wakeCandidates) { device in
                            Text(device.name).tag(device.name)
                        }
                    }
                    .pickerStyle(.menu)
                    .fixedSize()
                }
            }

            if let me = model.thisMac {
                Text(texts.agentInfo(me))
                    .font(.system(size: 10))
                    .foregroundStyle(.tertiary)
                    .monospacedDigit()
            }
        }
        .padding(.horizontal, Metrics.inset)
        .padding(.vertical, 6)
        .onAppear {
            loginItem.refresh()
        }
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

/// A title with optional explanation on the left and a control on the right, like System Settings.
private struct SettingRow<Control: View>: View {
    let title: String
    let detail: String?
    @ViewBuilder let control: Control

    var body: some View {
        HStack(alignment: .center, spacing: 12) {
            VStack(alignment: .leading, spacing: 1) {
                Text(title)
                    .font(.system(size: 12))
                if let detail {
                    Text(detail)
                        .font(.system(size: 10))
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            Spacer(minLength: 0)
            control
                .toggleStyle(.switch)
                .controlSize(.mini)
                .labelsHidden()
        }
    }
}
