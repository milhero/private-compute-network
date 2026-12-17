import PCNKit
import SwiftUI

/// "Pause this Mac" with its two modes, and "Wake PC".
struct ControlsSection: View {
    @Environment(NetworkModel.self) private var model
    @AppStorage(Preferences.pauseMode) private var preferredMode = PauseMode.afterJob

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            pauseControls
            WakeRow()
        }
    }

    // MARK: Pause

    private var pauseControls: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .center) {
                VStack(alignment: .leading, spacing: 2) {
                    Text("Pause this Mac")
                        .font(.system(size: 13))
                    if let hint = pauseHint {
                        Text(hint)
                            .font(.system(size: 11))
                            .foregroundStyle(model.pauseRequest == .failed ? AnyShapeStyle(Palette.blocked) : AnyShapeStyle(.secondary))
                    }
                }
                Spacer()
                Toggle("Pause this Mac", isOn: isPaused)
                    .toggleStyle(.switch)
                    .controlSize(.small)
                    .labelsHidden()
            }
            HStack {
                Text("When")
                    .font(.system(size: 11))
                    .foregroundStyle(.secondary)
                Spacer()
                Picker("When", selection: mode) {
                    Text("Now").tag(PauseMode.now)
                    Text("After current job").tag(PauseMode.afterJob)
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
            set: { on in Task { await model.setPause(on ? preferredMode : .off) } }
        )
    }

    /// Shows the active mode while paused, else the mode the switch will use.
    private var mode: Binding<PauseMode> {
        Binding(
            get: { currentMode.isPaused ? currentMode : preferredMode },
            set: { new in
                preferredMode = new
                if currentMode.isPaused { Task { await model.setPause(new) } }
            }
        )
    }

    private var pauseHint: LocalizedStringResource? {
        if model.pauseRequest == .failed { return "The agent did not accept the change." }
        if model.connection == .connected && !model.hubReachable { return "Needs the hub." }
        // The header already says "Paused"; only the pending case needs a word here.
        if currentMode == .afterJob, !(model.thisMac?.running.isEmpty ?? true) { return "Pauses after the current job." }
        return nil
    }
}

/// Wakes the PC through the hub (wake-on-LAN). Shown disabled, with the reason, when it cannot.
private struct WakeRow: View {
    @Environment(NetworkModel.self) private var model
    @AppStorage(Preferences.wakeTarget) private var preferredTarget = ""

    var body: some View {
        let target = model.wakeTarget(preferred: preferredTarget)
        Button {
            guard let target else { return }
            Task { await model.wake(target.name) }
        } label: {
            HStack(spacing: 10) {
                RowIcon(systemName: "power")
                VStack(alignment: .leading, spacing: 2) {
                    Text("Wake PC")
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

    private func hint(_ target: Device?) -> LocalizedStringResource {
        if model.wakeUnavailable { return "Not supported by this agent yet." }
        if !model.hubReachable { return "Needs the hub." }
        guard let target else { return "No device to wake. Set one up with pcn wake." }
        if target.online { return "\(target.name) is awake." }
        switch model.wakeRequest {
        case .sending: return "Sending…"
        case .failed: return "Could not wake \(target.name)."
        case .done where isWaking: return "Waking \(target.name)…"
        case .idle, .done: return "\(target.name) is asleep."
        }
    }
}
