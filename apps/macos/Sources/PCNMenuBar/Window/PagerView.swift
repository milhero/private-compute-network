import PCNKit
import SwiftUI

/// Which rows of a long list show, and the numbers of its pages to turn to.
struct PagerView: View {
    /// The open page, numbered from 1.
    let page: Int
    let size: Int
    let rows: Int
    /// The hub has rows after the last known one.
    let more: Bool
    /// There is room for the numbers only.
    let narrow: Bool
    let open: (Int) -> Void
    @Environment(\.texts) private var texts

    var body: some View {
        let count = Pages.count(rows: rows, size: size)
        if count > 1 || more {
            // The numbers stand in the middle of the table, whatever the text beside them says.
            ZStack {
                if !narrow {
                    Line(texts.pageRange(page, size: size, rows: rows, more: more), size: 12, color: Palette.secondaryText)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
                HStack(spacing: 2) {
                    arrow("chevron.left", .pagePrevious, page - 1, possible: page > 1)
                    ForEach(Array(Pages.numbers(page, of: count).enumerated()), id: \.offset) { _, number in
                        if let number { button(number) } else { gap }
                    }
                    if more { gap }
                    arrow("chevron.right", .pageNext, page + 1, possible: page < count || more)
                }
            }
            .padding(.top, 12)
            .padding(.bottom, 2)
        }
    }

    private func button(_ number: Int) -> some View {
        let text = number.formatted(.number.locale(texts.locale))
        return Button { open(number) } label: {
            Text(text).scaled(13).foregroundStyle(number == page ? Palette.text : Palette.secondaryText)
        }
        .buttonStyle(PageButtonStyle(open: number == page))
        .accessibilityLabel(texts.format(.pageNumber, text))
        .accessibilityAddTraits(number == page ? .isSelected : [])
    }

    private func arrow(_ symbol: String, _ key: TextKey, _ target: Int, possible: Bool) -> some View {
        Button { open(target) } label: {
            Image(systemName: symbol).scaled(11, .medium).foregroundStyle(Palette.secondaryText)
        }
        .buttonStyle(PageButtonStyle(open: false))
        .disabled(!possible)
        .opacity(possible ? 1 : 0.35)
        .help(texts[key])
        .accessibilityLabel(texts[key])
    }

    private var gap: some View {
        Text("…").scaled(13).foregroundStyle(Palette.secondaryText).frame(width: 30)
    }
}

/// A square surface under a page's number: raised on the open page, lit under the pointer.
private struct PageButtonStyle: ButtonStyle {
    let open: Bool

    func makeBody(configuration: Configuration) -> some View {
        Surface(configuration: configuration, open: open)
    }

    private struct Surface: View {
        let configuration: Configuration
        let open: Bool
        @Environment(\.isEnabled) private var isEnabled
        @Environment(\.fontScale) private var scale
        @State private var hovering = false

        var body: some View {
            configuration.label
                .frame(minWidth: 30 * scale, minHeight: 30 * scale)
                .contentShape(Rectangle())
                .background(open || configuration.isPressed ? Palette.selection : hovering && isEnabled ? Palette.hover : .clear,
                            in: RoundedRectangle(cornerRadius: Ui.controlRadius, style: .continuous))
                .onHover { hovering = $0 }
        }
    }
}
