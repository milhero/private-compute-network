import PCNKit
import SwiftUI

/// "Pause this Mac" with its two modes, letting it compute until a time, and waking a sleeping device.
struct ControlsSection: View {
    @Environment(NetworkModel.self) private var model
    @Environment(\.texts) private var texts
    @Environment(SettingsStore.self) private var store

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            if model.runtimeDown { RuntimeRow() }
            pauseControls
            // An exception is kept by the hub, so without it there is none to make or end.
            if model.hubReachable, let device = model.thisMacDevice, device.runsJobs { ExtendRow(device: device) }
            WakeRow()
        }
    }

    // MARK: Pause

    private var pauseControls: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .center) {
                VStack(alignment: .leading, spacing: 2) {
                    Text(texts[.pauseThisPc])
                        .font(.system(size: 13))
                    if let hint = pauseHint {
                        Text(hint)
                            .font(.system(size: 11))
                            .foregroundStyle(model.pauseRequest == .failed ? AnyShapeStyle(Palette.failure) : AnyShapeStyle(.secondary))
                    }
                }
                Spacer()
                Toggle(texts[.pauseThisPc], isOn: isPaused)
                    .toggleStyle(.switch)
                    .controlSize(.small)
                    .labelsHidden()
            }
            HStack {
                Text(texts[.when])
                    .font(.system(size: 11))
                    .foregroundStyle(.secondary)
                Spacer()
                Picker(texts[.when], selection: mode) {
                    Text(texts[.pauseNow]).tag(PauseMode.now)
                    Text(texts[.pauseAfterJob]).tag(PauseMode.afterJob)
                }
                .pickerStyle(.segmented)
                .controlSize(.small)
                .labelsHidden()
                .fixedSize()
            }
        }
        .padding(.horizontal, Metrics.inset)
        .padding(.top, 6)
        .padding(.bottom, 6)
        .disabled(!canPause)
    }

    /// Pausing is a hub operation; without the hub the switch cannot do anything.
    private var canPause: Bool {
        model.hubReachable && model.thisMac != nil
    }

    private var currentMode: PauseMode { model.thisMac?.paused ?? .off }

    private var isPaused: Binding<Bool> {
        Binding(
            get: { currentMode.isPaused },
            set: { on in Task { await model.setPause(on ? store.settings.pauseMode : .off) } }
        )
    }

    /// Shows the active mode while paused, else the mode the switch will use.
    private var mode: Binding<PauseMode> {
        Binding(
            get: { currentMode.isPaused ? currentMode : store.settings.pauseMode },
            set: { new in
                store.settings.pauseMode = new
                if currentMode.isPaused { Task { await model.setPause(new) } }
            }
        )
    }

    private var pauseHint: String? {
        if model.pauseRequest == .failed { return texts[.pauseRefused] }
        if model.connection == .connected && !model.hubReachable { return texts[.needsHub] }
        // The header already says "Paused"; only the pending case needs a word here.
        if currentMode == .afterJob, !(model.thisMac?.running.isEmpty ?? true) { return texts[.pausesAfterCurrentJob] }
        return nil
    }
}

/// Lets this Mac compute until a time, whatever would pause it. While that is in force it says
/// until when, and ends it.
private struct ExtendRow: View {
    let device: Device
    @Environment(NetworkModel.self) private var model
    @Environment(PageData.self) private var data
    @Environment(\.texts) private var texts
    @Environment(\.dismiss) private var dismiss
    @State private var refused: String?

    var body: some View {
        // The times on offer lie ahead, and an exception ends by itself.
        TimelineView(.periodic(from: .now, by: 60)) { context in
            VStack(alignment: .leading, spacing: 0) {
                choices(now: context.date)
                if let note = texts.extensionNote(device, now: context.date) {
                    HStack(spacing: 6) {
                        StateMark(.special)
                        Text(note)
                            .font(.system(size: 11))
                            .foregroundStyle(Palette.attention)
                            .fixedSize(horizontal: false, vertical: true)
                        Spacer(minLength: 8)
                        Button(texts[.extendedEnd]) { extend(until: nil) }
                            .controlSize(.small)
                    }
                    .padding(.leading, Metrics.inset + Metrics.iconSize + 10)
                    .padding(.trailing, Metrics.inset)
                    .padding(.bottom, 4)
                }
                if let refused {
                    Text(refused)
                        .font(.system(size: 11))
                        .foregroundStyle(Palette.failure)
                        .fixedSize(horizontal: false, vertical: true)
                        .padding(.leading, Metrics.inset + Metrics.iconSize + 10)
                        .padding(.trailing, Metrics.inset)
                        .padding(.bottom, 4)
                }
            }
        }
    }

    private func choices(now: Date) -> some View {
        Menu {
            ForEach(ExtensionTimes.suggested(now: now, zone: data.zone), id: \.self) { time in
                Button(texts.extensionTimeName(time)) { extend(until: time.until) }
            }
            Button(texts[.extendOther]) {
                // Asked on the device's page, where there is room for a clock.
                dismiss()
                WindowState.shared.askExtend(device.name)
                MainWindowController.shared.show()
            }
        } label: {
            HStack(spacing: 10) {
                RowIcon(systemName: "clock")
                Text(texts[.extend])
                    .font(.system(size: 13))
                Spacer(minLength: 0)
                Image(systemName: "chevron.right")
                    .font(.system(size: 10, weight: .semibold))
                    .foregroundStyle(.secondary)
            }
        }
        .menuStyle(.button)
        .menuIndicator(.hidden)
        .buttonStyle(MenuRowStyle())
    }

    private func extend(until: Date?) {
        refused = nil
        Task {
            do {
                try await model.extend(device: device.name, until: until)
            } catch {
                refused = texts.format(.extendFailed, texts.loadProblem(error))
            }
        }
    }
}

/// Starts the container runtime by hand. The agent also tries by itself; this is for not waiting.
private struct RuntimeRow: View {
    @Environment(NetworkModel.self) private var model
    @Environment(\.texts) private var texts

    var body: some View {
        Button {
            Task { await model.startRuntime() }
        } label: {
            HStack(spacing: 10) {
                RowIcon(systemName: "play.circle")
                VStack(alignment: .leading, spacing: 2) {
                    Text(texts[.runtimeStart])
                        .font(.system(size: 13))
                    Text(texts[hint])
                        .font(.system(size: 11))
                        .foregroundStyle(model.runtimeStartRequest == .failed ? AnyShapeStyle(Palette.failure) : AnyShapeStyle(.secondary))
                        .lineLimit(1)
                }
                Spacer(minLength: 0)
            }
        }
        .buttonStyle(MenuRowStyle())
        .disabled(model.runtimeStartRequest == .sending)
    }

    private var hint: TextKey {
        switch model.runtimeStartRequest {
        case .sending: .runtimeStarting
        case .failed: .runtimeStartFailed
        case .idle, .done: .runtimeStartHint
        }
    }
}

/// Wakes the PC through the hub (wake-on-LAN). Shown disabled, with the reason, when it cannot.
private struct WakeRow: View {
    @Environment(NetworkModel.self) private var model
    @Environment(\.texts) private var texts
    @Environment(SettingsStore.self) private var store

    var body: some View {
        let target = model.wakeTarget(preferred: store.settings.wakeTarget)
        Button {
            guard let target else { return }
            Task { await model.wake(target.name) }
        } label: {
            HStack(spacing: 10) {
                RowIcon(systemName: "power")
                VStack(alignment: .leading, spacing: 2) {
                    Text(texts.wakeTitle(target))
                        .font(.system(size: 13))
                    Text(hint(target))
                        .font(.system(size: 11))
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                }
                Spacer(minLength: 0)
            }
        }
        .buttonStyle(MenuRowStyle())
        .disabled(!isEnabled(target))
    }

    private func isEnabled(_ target: Device?) -> Bool {
        guard let target, model.hubReachable, !model.wakeUnavailable, !target.online else { return false }
        return model.wakeRequest != .sending && !isWaking
    }

    /// A wake signal was sent recently; the PC usually needs a minute to come up.
    private var isWaking: Bool {
        if case .done(let at) = model.wakeRequest { return Date.now.timeIntervalSince(at) < 90 }
        return false
    }

    private func hint(_ target: Device?) -> String {
        if model.wakeUnavailable { return texts[.wakeUnsupported] }
        if !model.hubReachable { return texts[.needsHub] }
        guard let target else { return texts[.wakeNoTarget] }
        if target.online { return texts.format(.wakeAwake, target.name) }
        switch model.wakeRequest {
        case .sending: return texts[.wakeSending]
        case .failed: return texts.format(.wakeFailed, target.name)
        case .done where isWaking: return texts.format(.wakeWaking, target.name)
        case .idle, .done: return texts.format(.wakeAsleep, target.name)
        }
    }
}
