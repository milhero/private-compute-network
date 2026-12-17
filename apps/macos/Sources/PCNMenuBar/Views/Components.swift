import SwiftUI

/// Shared measurements, so every section lines up on the same grid.
enum Metrics {
    static let width: CGFloat = 360
    static let inset: CGFloat = 14
    /// Rows that react to the pointer sit a little further out than text, like system menus.
    static let rowInset: CGFloat = 6
    static let iconSize: CGFloat = 26
}

/// A small bold section title with optional trailing detail, as in the Wi-Fi menu.
struct SectionHeader: View {
    let title: LocalizedStringKey
    var detail: String?

    var body: some View {
        HStack(alignment: .firstTextBaseline) {
            Text(title)
                .font(.system(size: 11, weight: .semibold))
                .foregroundStyle(.secondary)
            Spacer()
            if let detail {
                Text(detail)
                    .font(.system(size: 11))
                    .foregroundStyle(.tertiary)
                    .monospacedDigit()
            }
        }
        .padding(.horizontal, Metrics.inset)
        .padding(.top, 10)
        .padding(.bottom, 4)
    }
}

/// A coloured dot in front of a status text.
struct StateDot: View {
    let color: Color
    var size: CGFloat = 6

    var body: some View {
        Circle()
            .fill(color)
            .frame(width: size, height: size)
    }
}

/// A round, neutral icon in front of a row, like the device icons in the Bluetooth menu.
struct RowIcon: View {
    let systemName: String
    var tint: Color?

    var body: some View {
        Image(systemName: systemName)
            .font(.system(size: 12, weight: .medium))
            .foregroundStyle(tint.map { AnyShapeStyle($0) } ?? AnyShapeStyle(.secondary))
            .frame(width: Metrics.iconSize, height: Metrics.iconSize)
            .background(Circle().fill(.quaternary.opacity(0.6)))
    }
}

/// A thin horizontal gauge, used for CPU load.
struct LoadBar: View {
    let fraction: Double
    let color: Color

    var body: some View {
        Capsule()
            .fill(.quaternary)
            .frame(width: 36, height: 4)
            .overlay(alignment: .leading) {
                Capsule()
                    .fill(color)
                    .frame(width: max(3, 36 * min(max(fraction, 0), 1)), height: 4)
            }
    }
}

/// A full-width row that highlights under the pointer, like an item in a system menu.
struct MenuRowStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        MenuRow(configuration: configuration)
    }

    /// A separate view, because hover state belongs in a view rather than in the style.
    private struct MenuRow: View {
        let configuration: Configuration
        @Environment(\.isEnabled) private var isEnabled
        @State private var hovering = false

        var body: some View {
            configuration.label
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, Metrics.inset - Metrics.rowInset)
                .padding(.vertical, 5)
                .contentShape(Rectangle())
                .background(
                    RoundedRectangle(cornerRadius: 7, style: .continuous)
                        .fill(.primary.opacity(highlight))
                )
                .padding(.horizontal, Metrics.rowInset)
                .opacity(isEnabled ? 1 : 0.45)
                .onHover { hovering = $0 }
        }

        private var highlight: Double {
            guard isEnabled else { return 0 }
            if configuration.isPressed { return 0.14 }
            return hovering ? 0.08 : 0
        }
    }
}

/// A thin separator inset to the content, between groups of the window.
struct GroupDivider: View {
    var body: some View {
        Divider()
            .padding(.horizontal, Metrics.inset)
            .padding(.vertical, 4)
    }
}
