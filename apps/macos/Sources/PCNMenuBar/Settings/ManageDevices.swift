import AppKit
import PCNKit
import SwiftUI

/// Adds devices to the network and removes them. Only a device with the role admin may.
struct ManageDevicesRow: View {
    @Environment(\.texts) private var texts
    @Environment(NetworkModel.self) private var model
    @Environment(PageData.self) private var data
    /// Every other member, also those that only send jobs and are not shown as devices elsewhere.
    @State private var others: [Device] = []
    @State private var invitation: DeviceInvitation?
    @State private var asked: Device?
    @State private var removing = false
    @State private var problem: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            SettingRow(title: texts[.manageDevices], problem: problem) {
                HStack(spacing: 8) {
                    Button(texts[.addDevice]) {
                        invitation = DeviceInvitation(backend: data.backend, hub: model.thisMac?.hub)
                    }
                    Menu(texts[.removeDevice]) {
                        if others.isEmpty { Text(texts[.removeDeviceNone]) }
                        ForEach(others) { device in
                            Button(device.name) { asked = device }
                        }
                    }
                    .fixedSize()
                    .disabled(removing)
                }
                .disabled(!allowed)
            }
            if let permit {
                Text(texts.format(.manageDevicesNotAllowed, permit))
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .textSelection(.enabled)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
        .task(id: allowed) { await load() }
        .sheet(item: $invitation, onDismiss: { Task { await changed() } }) { InviteSheet(invitation: $0) }
        .confirmationDialog(texts.format(.removeDeviceTitle, asked?.name ?? ""), isPresented: asking, titleVisibility: .visible, presenting: asked) { device in
            Button(texts[.removeDeviceConfirm], role: .destructive) { Task { await remove(device) } }
            Button(texts[.cancel], role: .cancel) {}
        } message: { _ in
            Text(texts[.removeDeviceBody])
        }
    }

    private var allowed: Bool {
        model.hubReachable && model.thisMacDevice?.roles.contains("admin") == true
    }

    /// What to run on the hub so that this Mac may manage devices; nil when it may or nobody knows.
    private var permit: String? {
        guard model.hubReachable, let device = model.thisMacDevice, !device.roles.isEmpty, !allowed else { return nil }
        // The role admin goes only with client.
        return "pcn-hub grant \(device.name) " + (device.roles.contains("client") ? "admin" : "client,admin")
    }

    private var asking: Binding<Bool> {
        Binding(get: { asked != nil }, set: { if !$0 { asked = nil } })
    }

    private func load() async {
        guard allowed, let list = try? await data.backend.devices() else { return }
        others = list.filter { $0.name != model.thisMac?.device }
            .sorted { $0.name.localizedStandardCompare($1.name) == .orderedAscending }
    }

    private func changed() async {
        await model.refresh()
        await load()
    }

    private func remove(_ device: Device) async {
        removing = true
        defer { removing = false }
        do {
            try await data.backend.remove(device: device.name)
            problem = nil
        } catch {
            problem = texts.format(.removeDeviceFailed, texts.loadProblem(error))
        }
        await changed()
    }
}

/// Leads through letting one device in: its purpose, the command for it, the number it shows.
private struct InviteSheet: View {
    @Bindable var invitation: DeviceInvitation
    @Environment(\.texts) private var texts
    @Environment(\.dismiss) private var dismiss
    @State private var number = ""
    @State private var copied = false
    @FocusState private var typing: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 16) {
            Text(texts[.addDevice]).font(.headline)
            content
            if let problem = invitation.problem {
                Text(texts.loadProblem(problem))
                    .foregroundStyle(Palette.failure)
                    .fixedSize(horizontal: false, vertical: true)
            }
            HStack(spacing: 8) {
                Spacer()
                buttons
            }
        }
        .padding(20)
        .frame(width: 460)
        .interactiveDismissDisabled(invitation.busy)
        .task {
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(1))
                await invitation.look()
            }
        }
        .onDisappear { Task { await invitation.close() } }
    }

    @ViewBuilder private var content: some View {
        switch invitation.step {
        case .purpose:
            Picker(texts[.invitePurpose], selection: $invitation.purpose) {
                ForEach(DevicePurpose.allCases) { Text(label($0)).tag($0) }
            }
            .pickerStyle(.radioGroup)
            wrapping(detail(invitation.purpose)).font(.caption).foregroundStyle(.secondary)
            if invitation.purpose.mayManage {
                Toggle(texts[.inviteAdmin], isOn: $invitation.managing)
            }
        case .code(let made):
            wrapping(texts[invitation.purpose == .homeAssistant ? .inviteHomeAssistantCode : .inviteCommand])
            if let command = invitation.command {
                HStack(alignment: .top, spacing: 8) {
                    wrapping(command)
                        .font(.system(.body, design: .monospaced))
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    Button(copied ? texts[.copied] : texts[.copy]) {
                        NSPasteboard.general.clearContents()
                        copied = NSPasteboard.general.setString(command, forType: .string)
                    }
                }
                .padding(12)
                .background(.quaternary, in: .rect(cornerRadius: 8))
            }
            if invitation.purpose == .homeAssistant, let address = invitation.address {
                wrapping(texts.format(.inviteHubAddress, address)).textSelection(.enabled)
            }
            HStack(spacing: 8) {
                ProgressView().controlSize(.small)
                Text(texts.format(.inviteWaiting, made.expires.map(texts.timeOfDay) ?? "–"))
                    .foregroundStyle(.secondary)
                    .monospacedDigit()
            }
        case .number(let waiting):
            wrapping(texts.format(.inviteNumber, waiting.device, waiting.system))
            TextField(texts.format(.inviteNumber, waiting.device, waiting.system), text: $number, prompt: Text(verbatim: "000 000"))
                .labelsHidden()
                .textFieldStyle(.roundedBorder)
                .font(.system(.title2, design: .monospaced))
                .frame(width: 150)
                .focused($typing)
                .onAppear { typing = true }
            if waiting.replaces {
                wrapping(texts.format(.inviteReplaces, waiting.device)).font(.caption).foregroundStyle(.secondary)
            }
            if invitation.wrong {
                wrapping(texts.format(.inviteWrong, waiting.device, String(waiting.triesLeft))).foregroundStyle(Palette.failure)
            }
        case .done(let device):
            Text(texts.format(.inviteDone, device.device))
        case .expired:
            Text(texts[.inviteExpired])
        case .refused:
            Text(texts[.inviteRefused])
        }
    }

    @ViewBuilder private var buttons: some View {
        if case .done = invitation.step {
            Button(texts[.logClose]) { dismiss() }.keyboardShortcut(.defaultAction)
        } else {
            Button(texts[.cancel], role: .cancel) { dismiss() }
                .keyboardShortcut(.cancelAction)
                .disabled(invitation.busy)
        }
        switch invitation.step {
        case .purpose, .expired, .refused:
            Button(invitation.step == .purpose ? texts[.inviteNext] : texts[.inviteAgain]) {
                (number, copied) = ("", false)
                Task { await invitation.start() }
            }
            .keyboardShortcut(.defaultAction)
            .disabled(invitation.busy)
        case .number:
            Button(texts[.inviteLetIn]) {
                let typed = number
                number = ""
                Task { await invitation.confirm(typed) }
            }
            .keyboardShortcut(.defaultAction)
            .disabled(invitation.busy || DeviceInvitation.number(number) == nil)
        case .code, .done:
            EmptyView()
        }
    }

    private func wrapping(_ text: String) -> some View {
        Text(text).fixedSize(horizontal: false, vertical: true)
    }

    private func label(_ purpose: DevicePurpose) -> String {
        switch purpose {
        case .both: texts[.inviteBoth]
        case .run: texts[.inviteRun]
        case .runApp: texts[.inviteRunApp]
        case .send: texts[.inviteSend]
        case .homeAssistant: texts[.inviteHomeAssistant]
        }
    }

    private func detail(_ purpose: DevicePurpose) -> String {
        switch purpose {
        case .both: texts[.inviteBothDetail]
        case .run: texts[.inviteRunDetail]
        case .runApp: texts[.inviteRunAppDetail]
        case .send: texts[.inviteSendDetail]
        case .homeAssistant: texts[.inviteHomeAssistantDetail]
        }
    }
}
