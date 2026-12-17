import PCNKit
import SwiftUI

/// The top of the window: what this Mac is doing, in one calm sentence.
struct HeaderView: View {
    @Environment(NetworkModel.self) private var model
    let isMock: Bool

    var body: some View {
        let state = model.menuBarState
        // Not being set up yet is not a fault, so it stays neutral rather than red.
        let calm = model.connection == .notConfigured || model.connection == .starting
        let color = calm ? Palette.idle : Palette.color(for: state)
        HStack(spacing: 11) {
            Image(systemName: state.symbolName)
                .font(.system(size: 15, weight: .semibold))
                .foregroundStyle(color)
                .frame(width: 32, height: 32)
                .background(Circle().fill(color.opacity(0.16)))
                .contentTransition(.symbolEffect(.replace))

            VStack(alignment: .leading, spacing: 2) {
                Text(title)
                    .font(.system(size: 13, weight: .semibold))
                Text(subtitle)
                    .font(.system(size: 11))
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            Spacer(minLength: 0)
            if isMock {
                Text("Demo data")
                    .font(.system(size: 10, weight: .medium))
                    .foregroundStyle(.secondary)
                    .padding(.horizontal, 6)
                    .padding(.vertical, 2)
                    .background(Capsule().strokeBorder(.quaternary))
            }
        }
        .padding(.horizontal, Metrics.inset)
        .padding(.top, 14)
        .padding(.bottom, 8)
        .accessibilityElement(children: .combine)
    }

    private var title: LocalizedStringResource {
        switch model.connection {
        case .starting: return "Connecting…"
        case .notConfigured: return "Not set up"
        case .agentUnreachable: return "Agent not running"
        case .unauthorized: return "Access denied"
        case .agentError: return "Agent not responding"
        case .connected: break
        }
        switch model.menuBarState {
        case .idle: return "Ready"
        case .computing: return "Computing"
        case .paused: return "Paused"
        case .blocked: return "Not taking jobs"
        case .hubUnreachable: return "Hub unreachable"
        case .agentNotRunning: return "Agent not running"
        }
    }

    private var subtitle: LocalizedStringResource {
        switch model.connection {
        case .starting: return "Looking for the local agent."
        case .notConfigured: return "This Mac has not joined a network yet. Add it with pcn-agent enroll."
        case .agentUnreachable: return "Start pcn-agent. This window updates by itself."
        case .unauthorized: return "The agent did not accept the token in local-api.json."
        case .agentError: return "It sent an answer this app does not understand."
        case .connected: break
        }
        let me = model.thisMac
        switch model.menuBarState {
        case .idle:
            return "This Mac is waiting for jobs."
        case .computing:
            let jobs = me?.running ?? []
            let name = jobs.first.map { "\($0.spec.name) · \($0.spec.project)" } ?? ""
            if me?.paused == .afterJob { return "Pauses after \(name)." }
            return jobs.count > 1 ? "\(name) and \(jobs.count - 1) more" : "\(name)"
        case .paused:
            return "This Mac takes no new jobs."
        case .blocked:
            return "\(Format.reason(me?.blocked ?? ""))"
        case .hubUnreachable:
            if let last = model.lastHubUpdate { return "Last known state from \(last.formatted(date: .omitted, time: .shortened))." }
            return "Jobs already on this Mac continue."
        case .agentNotRunning:
            return "Start pcn-agent. This window updates by itself."
        }
    }
}
