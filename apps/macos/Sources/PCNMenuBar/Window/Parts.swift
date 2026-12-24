import AppKit
import PCNKit
import SwiftUI

/// The window's measurements, from the design tokens where they have one.
enum Ui {
    static let sidebarWidth: CGFloat = 244
    static let pagePadding: CGFloat = 28
    static let gap = CGFloat(Tokens.Space.large)
    static let logWidth: CGFloat = 440
    static let cardRadius = CGFloat(Tokens.Radius.card)
    static let controlRadius = CGFloat(Tokens.Radius.control)
    /// The strip at the top that holds the traffic lights and moves the window.
    static let titleBar: CGFloat = 28
    /// A running or waiting job's row.
    static let rowHeight: CGFloat = 36
}

/// The pages of the window. Settings are not one of them: they open in the settings window.
enum PageKind: Hashable {
    case now, history, statistics
    /// One device, named by `WindowState.device`.
    case device
}

extension EnvironmentValues {
    /// The chosen text size as a factor on every font of the window.
    @Entry var fontScale: CGFloat = 1
}

extension FontSize {
    var scale: CGFloat {
        switch self {
        case .small: CGFloat(Tokens.FontScale.small)
        case .normal: CGFloat(Tokens.FontScale.normal)
        case .large: CGFloat(Tokens.FontScale.large)
        }
    }
}

private struct ScaledFont: ViewModifier {
    @Environment(\.fontScale) private var scale
    let size: CGFloat
    let weight: Font.Weight
    let mono: Bool

    func body(content: Content) -> some View {
        content
            .font(.system(size: size * scale, weight: weight, design: mono ? .monospaced : .default))
            .monospacedDigit()
    }
}

extension View {
    /// A font of the design's size, grown or shrunk by the chosen text size, with digits of one width.
    func scaled(_ size: CGFloat, _ weight: Font.Weight = .regular, mono: Bool = false) -> some View {
        modifier(ScaledFont(size: size, weight: weight, mono: mono))
    }
}

/// One line of text that ends in an ellipsis when it does not fit. Names of jobs, devices and
/// projects are set in SF Mono and show in full on hover.
struct Line: View {
    let text: String
    var size: CGFloat = 13
    var weight: Font.Weight = .regular
    var color: Color = Palette.text
    var mono = false
    var hover: String?

    init(_ text: String, size: CGFloat = 13, weight: Font.Weight = .regular, color: Color = Palette.text,
         mono: Bool = false, hover: String? = nil) {
        self.text = text
        self.size = size
        self.weight = weight
        self.color = color
        self.mono = mono
        self.hover = hover ?? (mono ? text : nil)
    }

    var body: some View {
        Text(text)
            .scaled(size, weight, mono: mono)
            .foregroundStyle(color)
            .lineLimit(1)
            .truncationMode(.tail)
            .help(hover ?? "")
    }
}

/// Text that wraps onto more lines.
struct Wrapping: View {
    let text: String
    var size: CGFloat = 12
    var color: Color = Palette.secondaryText

    init(_ text: String, size: CGFloat = 12, color: Color = Palette.secondaryText) {
        self.text = text
        self.size = size
        self.color = color
    }

    var body: some View {
        Text(text)
            .scaled(size)
            .foregroundStyle(color)
            .fixedSize(horizontal: false, vertical: true)
            .frame(maxWidth: .infinity, alignment: .leading)
    }
}

/// A small title above a group of rows.
struct Caption: View {
    let text: String

    init(_ text: String) { self.text = text }

    var body: some View {
        Line(text, size: 12, weight: .medium, color: Palette.secondaryText)
    }
}

/// A job's or device's name in SF Mono with a detail after it, such as its project; the detail gives way first.
struct NameLine: View {
    let name: String
    var size: CGFloat = 13
    var weight: Font.Weight = .regular
    var detail: String?
    var detailSize: CGFloat = 13
    var detailMono = false
    var spacing: CGFloat = 8

    var body: some View {
        // Both whole when they fit. Otherwise the name comes first and is trimmed, and the
        // detail keeps room for at least a letter and an ellipsis instead of a cut glyph.
        ViewThatFits(in: .horizontal) {
            line(trimmed: false)
            line(trimmed: true)
        }
    }

    private func line(trimmed: Bool) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: spacing) {
            Line(name, size: size, weight: weight, mono: true)
                .layoutPriority(1)
                .fixedSize(horizontal: !trimmed, vertical: false)
            if let detail, !detail.isEmpty {
                Line(detail, size: detailSize, color: Palette.secondaryText, mono: detailMono)
                    .frame(minWidth: trimmed ? 3 * detailSize : nil, alignment: .leading)
                    .fixedSize(horizontal: !trimmed, vertical: false)
            }
        }
    }
}

/// The sign of a state before a text that may be shortened.
struct Marked: View {
    let mark: Mark
    let text: String
    var size: CGFloat = 13
    var weight: Font.Weight = .regular
    var color: Color = Palette.secondaryText
    var mono = false

    var body: some View {
        HStack(spacing: 8) {
            StateMark(mark)
            Line(text, size: size, weight: weight, color: color, mono: mono)
        }
    }
}

struct Hairline: View {
    var body: some View {
        Rectangle().fill(Palette.line).frame(height: 1)
    }
}

/// The raised surface with rounded corners: no border, no shadow.
struct Card<Content: View>: View {
    var spacing: CGFloat = 12
    var padding = EdgeInsets(top: 16, leading: 16, bottom: 16, trailing: 16)
    @ViewBuilder var content: Content

    var body: some View {
        VStack(alignment: .leading, spacing: spacing) { content }
            .padding(padding)
            .frame(maxWidth: .infinity, alignment: .topLeading)
            .background(Palette.card, in: RoundedRectangle(cornerRadius: Ui.cardRadius, style: .continuous))
    }
}

/// A part of a page without a card around it: its title, a count or a control at the end, a line,
/// and the content below.
struct PageSection<End: View, Content: View>: View {
    let title: String
    @ViewBuilder var end: End
    @ViewBuilder var content: Content
    @Environment(\.fontScale) private var scale

    init(_ title: String, @ViewBuilder end: () -> End, @ViewBuilder content: () -> Content) {
        self.title = title
        self.end = end()
        self.content = content()
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 12) {
                Line(title, weight: .semibold)
                    .accessibilityAddTraits(.isHeader)
                Spacer(minLength: 0)
                end
            }
            .frame(minHeight: 28 * scale)
            Hairline().padding(.top, 4)
            content
        }
        .frame(maxWidth: .infinity, alignment: .topLeading)
    }
}

extension PageSection where End == EmptyView {
    init(_ title: String, @ViewBuilder content: () -> Content) {
        self.init(title, end: { EmptyView() }, content: content)
    }
}

/// One number with its title above and a detail below.
struct Figure {
    let title: String
    let value: String
    let detail: String
}

/// Figures side by side; in two rows when the page is too narrow for their values.
struct FigureRow: View {
    let figures: [Figure]
    let width: CGFloat
    @Environment(\.fontScale) private var scale

    var body: some View {
        let all = max(figures.count, 1)
        let columns = width > 0 && (width - CGFloat(all - 1) * Ui.gap) / CGFloat(all) < 150 * scale ? (all + 1) / 2 : all
        Grid(alignment: .topLeading, horizontalSpacing: Ui.gap, verticalSpacing: Ui.gap) {
            ForEach(Array(stride(from: 0, to: figures.count, by: columns)), id: \.self) { start in
                GridRow {
                    ForEach(start..<min(start + columns, figures.count), id: \.self) { index in
                        content(figures[index])
                    }
                }
            }
        }
    }

    private func content(_ figure: Figure) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Line(figure.title, color: Palette.secondaryText)
            Line(figure.value, size: 20, weight: .semibold).minimumScaleFactor(0.6)
            Line(figure.detail, size: 12, color: Palette.secondaryText, hover: figure.detail)
        }
        .frame(maxWidth: .infinity, alignment: .topLeading)
        .accessibilityElement(children: .combine)
    }
}

/// A button in the design's shape. The accent one is the main action of its group; a quiet one
/// shows its surface only under the pointer.
struct ShapeButtonStyle: ButtonStyle {
    enum Kind { case normal, quiet, accent }
    var kind: Kind = .normal

    func makeBody(configuration: Configuration) -> some View {
        Shape(configuration: configuration, kind: kind)
    }

    private struct Shape: View {
        let configuration: Configuration
        let kind: Kind
        @Environment(\.isEnabled) private var isEnabled
        @Environment(\.fontScale) private var scale
        @State private var hovering = false

        var body: some View {
            configuration.label
                .scaled(13, .medium)
                .labelStyle(.titleAndIcon)
                .foregroundStyle(foreground)
                .lineLimit(1)
                .padding(.horizontal, 12)
                .frame(minHeight: 28 * scale)
                .background(fill, in: RoundedRectangle(cornerRadius: Ui.controlRadius, style: .continuous))
                .contentShape(RoundedRectangle(cornerRadius: Ui.controlRadius, style: .continuous))
                .opacity(isEnabled ? 1 : 0.45)
                .onHover { hovering = $0 }
        }

        private var foreground: Color {
            switch kind {
            case .accent: Palette.onAccent
            case .normal: Palette.text
            case .quiet: Palette.secondaryText
            }
        }

        private var fill: Color {
            switch kind {
            case .accent: configuration.isPressed ? Palette.accent.opacity(0.8) : hovering ? Palette.accent.opacity(0.88) : Palette.accent
            case .normal: configuration.isPressed || hovering ? Palette.hover : Palette.selection
            case .quiet: configuration.isPressed ? Palette.selection : hovering ? Palette.hover : .clear
            }
        }
    }
}

/// A full-width row that lights up under the pointer.
struct RowStyle: ButtonStyle {
    var vertical: CGFloat = 5

    func makeBody(configuration: Configuration) -> some View {
        HoverRow(vertical: vertical, pressed: configuration.isPressed) { configuration.label }
    }
}

/// The surface of a row under the pointer, for rows that are buttons and rows with a menu.
struct HoverRow<Content: View>: View {
    var vertical: CGFloat = 5
    var horizontal: CGFloat = 6
    /// Pressed, or the row of what is open.
    var pressed = false
    @ViewBuilder var content: Content
    @State private var hovering = false

    var body: some View {
        content
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.horizontal, horizontal)
            .padding(.vertical, vertical)
            .contentShape(Rectangle())
            .background(pressed ? Palette.selection : hovering ? Palette.hover : .clear,
                        in: RoundedRectangle(cornerRadius: Ui.controlRadius, style: .continuous))
            .onHover { hovering = $0 }
    }
}

/// A job in a short list: its state, its name with a detail, and when it ended. A click opens its log.
struct JobRow: View {
    let job: Job
    let detail: String
    let trailing: String
    @Environment(WindowState.self) private var window
    @Environment(\.texts) private var texts

    var body: some View {
        Button { window.showLog(job) } label: {
            HStack(spacing: 10) {
                StateMark(Mark(job.state))
                NameLine(name: Texts.jobTitle(job), detail: detail, spacing: 10)
                Spacer(minLength: 0)
                Line(trailing, size: 12, color: Palette.secondaryText)
                    .fixedSize()
            }
        }
        .buttonStyle(RowStyle())
        .padding(.horizontal, -6)
        .help(texts.stateName(job.state))
        .accessibilityLabel(Texts.jobName(job))
    }
}

/// A line in place of content that could not be loaded, with a button to try again.
struct FailureLine: View {
    let message: String
    let retry: () -> Void
    @Environment(\.texts) private var texts

    var body: some View {
        HStack(spacing: 12) {
            Text(texts.format(.loadFailed, message))
                .scaled(13)
                .foregroundStyle(Palette.attention)
                .fixedSize(horizontal: false, vertical: true)
            Button { retry() } label: {
                Label(texts[.retry], systemImage: "arrow.clockwise")
            }
            .buttonStyle(ShapeButtonStyle(kind: .quiet))
        }
    }
}

/// A page of the window: a title row with its controls on the right, and scrolling content.
struct PageFrame<Note: View, Controls: View, Content: View>: View {
    let title: String
    /// Set in SF Mono when it is the name of a device.
    var mono = false
    /// Below the title: a sentence on the situation, or a device's state.
    @ViewBuilder var note: Note
    @ViewBuilder var controls: Controls
    @ViewBuilder var content: Content

    var body: some View {
        VStack(spacing: 0) {
            HStack(alignment: .top, spacing: 16) {
                VStack(alignment: .leading, spacing: 4) {
                    Line(title, size: 24, weight: .semibold, mono: mono)
                        .accessibilityAddTraits(.isHeader)
                    note
                }
                .layoutPriority(1)
                Spacer(minLength: 0)
                // The title gives way, not the words on the buttons.
                controls.fixedSize()
            }
            .padding(.horizontal, Ui.pagePadding)
            .padding(.top, Ui.titleBar + 10)
            .padding(.bottom, 18)
            ScrollView {
                content
                    .frame(maxWidth: .infinity, alignment: .topLeading)
                    .padding(.horizontal, Ui.pagePadding)
                    .padding(.bottom, Ui.pagePadding)
            }
        }
    }
}

extension PageFrame where Note == EmptyView {
    init(title: String, @ViewBuilder controls: () -> Controls, @ViewBuilder content: () -> Content) {
        self.init(title: title, note: { EmptyView() }, controls: controls, content: content)
    }
}

/// Its children side by side in the width it is offered, shared by weight as in a star grid,
/// all as tall as the tallest. It never asks for more width than it is given.
struct WeightedColumns: Layout {
    var weights: [CGFloat]
    var spacing: CGFloat = 12

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let width = proposal.width ?? 600
        let widths = Self.widths(width, weights: weights(for: subviews), spacing: spacing)
        let height = subviews.indices.map { subviews[$0].sizeThatFits(ProposedViewSize(width: widths[$0], height: nil)).height }.max() ?? 0
        return CGSize(width: width, height: height)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        let widths = Self.widths(bounds.width, weights: weights(for: subviews), spacing: spacing)
        var x = bounds.minX
        for index in subviews.indices {
            subviews[index].place(at: CGPoint(x: x, y: bounds.minY), anchor: .topLeading,
                                  proposal: ProposedViewSize(width: widths[index], height: bounds.height))
            x += widths[index] + spacing
        }
    }

    private func weights(for subviews: Subviews) -> [CGFloat] {
        subviews.indices.map { $0 < weights.count ? weights[$0] : 1 }
    }

    static func widths(_ total: CGFloat, weights: [CGFloat], spacing: CGFloat) -> [CGFloat] {
        let free = max(0, total - spacing * CGFloat(weights.count - 1))
        let sum = max(weights.reduce(0, +), 1)
        return weights.map { free * $0 / sum }
    }
}

extension Calendar {
    /// Gregorian in the given zone, for days as the user sees them.
    static func days(in zone: TimeZone) -> Calendar {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = zone
        return calendar
    }
}
