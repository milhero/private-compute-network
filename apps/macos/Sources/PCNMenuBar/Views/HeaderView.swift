import PCNKit
import SwiftUI

/// The top of the window: what this Mac is doing, in one sentence.
struct HeaderView: View {
    @Environment(NetworkModel.self) private var model
    @Environment(\.texts) private var texts
    let isMock: Bool

    var body: some View {
        let state = model.menuBarState
        HStack(spacing: 11) {
            Image(systemName: state.symbolName)
                .font(.system(size: 15, weight: .semibold))
                .foregroundStyle(color)
                .frame(width: 32, height: 32)
                .background(Circle().fill(color.opacity(0.16)))
                .contentTransition(.symbolEffect(.replace))

            VStack(alignment: .leading, spacing: 2) {
                Text(texts.headerTitle(model.state))
                    .font(.system(size: 13, weight: .semibold))
                Text(texts.headerSubtitle(model.state))
                    .font(.system(size: 11))
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            Spacer(minLength: 0)
            if isMock {
                Text(texts[.macDemoData])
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

    private var color: Color {
        switch (model.connection, model.menuBarState) {
        // Not being set up yet is not a fault, so it stays neutral rather than red.
        case (.notConfigured, _), (.starting, _): Palette.secondaryText
        case (_, .computing): Palette.accent
        case (_, .hubUnreachable), (_, .agentNotRunning): Palette.failure
        case (_, .idle), (_, .paused), (_, .blocked): Palette.secondaryText
        }
    }
}
