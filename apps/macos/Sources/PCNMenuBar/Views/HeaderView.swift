import PCNKit
import SwiftUI

/// The top of the window: what this Mac is doing, in one sentence.
struct HeaderView: View {
    @Environment(NetworkModel.self) private var model
    @Environment(\.texts) private var texts
    @Environment(\.accent) private var accent
    let isMock: Bool

    var body: some View {
        let state = model.menuBarState
        // Not being set up yet is not a fault, so it stays neutral rather than red.
        let color = neutral ? Palette.secondaryText : Palette.color(for: state, accent: accent)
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

    private var neutral: Bool {
        switch model.connection {
        case .notConfigured, .starting: true
        default: false
        }
    }

    private var title: String {
        texts.headerTitle(connection: model.connection, state: model.menuBarState)
    }

    private var subtitle: String {
        texts.headerSubtitle(connection: model.connection, state: model.menuBarState,
                             thisMac: model.thisMac, lastHubUpdate: model.lastHubUpdate)
    }
}
