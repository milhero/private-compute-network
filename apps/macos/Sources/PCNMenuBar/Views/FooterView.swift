import PCNKit
import SwiftUI

/// Settings (folded away by default) and Quit, styled like the last items of a system menu.
struct FooterView: View {
    @State private var showsSettings = false

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Button {
                withAnimation(.snappy(duration: 0.2)) { showsSettings.toggle() }
            } label: {
                HStack {
                    Text("Settings")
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
                    Text("Quit")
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
    @AppStorage(Preferences.notifyOnFinish) private var notify = true
    @AppStorage(Preferences.wakeTarget) private var wakeTarget = ""

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            SettingRow(title: "Notifications", detail: notificationDetail) {
                Toggle("Notifications", isOn: $notify)
                    .disabled(!notifier.isAvailable)
            }
            .onChange(of: notify) { _, on in
                if on { notifier.requestPermission() }
            }

            SettingRow(title: "Open at login", detail: loginDetail) {
                Toggle("Open at login", isOn: Binding(get: { loginItem.isEnabled }, set: { loginItem.set($0) }))
                    .disabled(!loginItem.isAvailable)
            }

            if model.wakeCandidates.count > 1 {
                SettingRow(title: "PC to wake", detail: nil) {
                    Picker("PC to wake", selection: $wakeTarget) {
                        ForEach(model.wakeCandidates) { device in
                            Text(device.name).tag(device.name)
                        }
                    }
                    .pickerStyle(.menu)
                    .fixedSize()
                }
            }

            if let me = model.thisMac {
                Text(agentInfo(me))
                    .font(.system(size: 10))
                    .foregroundStyle(.tertiary)
                    .monospacedDigit()
            }
        }
        .padding(.horizontal, Metrics.inset)
        .padding(.vertical, 6)
        .onAppear {
            loginItem.refresh()
            // Show the device that is actually used when nothing was chosen yet.
            if wakeTarget.isEmpty, let target = model.wakeTarget(preferred: nil) { wakeTarget = target.name }
        }
    }

    private var notificationDetail: LocalizedStringResource? {
        if !notifier.isAvailable { return "Only in the built app." }
        if notifier.isDenied && notify { return "Turned off in System Settings." }
        return "When a job finishes or fails."
    }

    private var loginDetail: LocalizedStringResource? {
        if !loginItem.isAvailable { return "Only in the built app." }
        if loginItem.needsApproval { return "Needs your approval in System Settings." }
        return nil
    }

    private func agentInfo(_ status: LocalStatus) -> String {
        var parts = [status.device]
        if let version = status.agentVersion { parts.append(String(localized: "agent \(version)")) }
        if status.cacheLimit.bytes > 0 {
            parts.append(String(localized: "cache \(Format.bytes(status.cacheUsed)) of \(Format.bytes(status.cacheLimit))"))
        }
        return parts.joined(separator: " · ")
    }
}

/// A title with optional explanation on the left and a control on the right, like System Settings.
private struct SettingRow<Control: View>: View {
    let title: LocalizedStringKey
    let detail: LocalizedStringResource?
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
