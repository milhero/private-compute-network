import AppKit
import PCNKit
import SwiftUI

/// A job's log beside a list. A running job's log is followed as it is written; a finished one
/// is read once. Only the last part of a very long log is kept on screen.
struct LogPane: View {
    let job: Job
    @Environment(PageData.self) private var data
    @Environment(WindowState.self) private var window
    @Environment(\.texts) private var texts
    @Environment(\.accent) private var accent
    @Environment(\.onAccent) private var onAccent
    @Environment(\.fontScale) private var scale
    @State private var text = ""
    @State private var note: String?
    @State private var live = false
    @State private var copied = false

    private static let maxBytes = 200_000

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 8) {
                Line(texts.format(.logTitle, Texts.jobTitle(job)), weight: .semibold, hover: Texts.jobName(job))
                Spacer(minLength: 4)
                if live {
                    Text(texts[.logLive])
                        .scaled(11, .semibold)
                        .foregroundStyle(onAccent)
                        .padding(.horizontal, 7)
                        .padding(.vertical, 1)
                        .background(accent, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
                }
                Button { copy() } label: { Image(systemName: copied ? "checkmark" : "doc.on.doc") }
                    .buttonStyle(ShapeButtonStyle(kind: .quiet))
                    .disabled(text.isEmpty)
                    .help(texts[copied ? .logCopied : .logCopy])
                    .accessibilityLabel(texts[copied ? .logCopied : .logCopy])
                Button { window.log = nil } label: { Label(texts[.logClose], systemImage: "xmark") }
                    .buttonStyle(ShapeButtonStyle(kind: .quiet))
                    .keyboardShortcut(.cancelAction)
            }
            .padding(EdgeInsets(top: Ui.titleBar + 10, leading: 16, bottom: 10, trailing: 10))
            // A finished job has no card any more; its comparison shows here, above the log.
            JobDetailsView(job: job)
                .id(job.id)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, 16)
                .padding(.bottom, 10)
            LogTextView(text: note ?? text, dimmed: note != nil, fontSize: 12 * scale)
        }
        .frame(width: Ui.logWidth)
        .frame(maxHeight: .infinity)
        .background(Palette.sidebar)
        .overlay(alignment: .leading) { Rectangle().fill(Palette.line).frame(width: 1) }
        .task { await follow() }
    }

    /// The part of the log on screen, for a ticket or a coding agent.
    private func copy() {
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(text, forType: .string)
        copied = true
        Task {
            try? await Task.sleep(for: .seconds(2))
            copied = false
        }
    }

    /// Reads the log as a stream in both cases: a running job's log goes on until the job ends,
    /// a finished one ends at once. Pieces are collected and drawn a few times a second: a long
    /// log arrives in thousands of pieces, and drawing each would hold up the window.
    private func follow() async {
        let buffer = LogBuffer(limit: Self.maxBytes)
        live = job.state.isActive || job.state == .queued
        let drawing = Task { @MainActor in
            while !Task.isCancelled {
                if let piece = buffer.take() { text = piece }
                try? await Task.sleep(for: .milliseconds(150))
            }
        }
        defer { drawing.cancel() }
        do {
            for try await piece in data.backend.followLog(job: job.id, offset: 0) {
                buffer.append(piece)
            }
            drawing.cancel()
            if let piece = buffer.take() { text = piece }
            live = false
            if buffer.isEmpty && text.isEmpty { note = texts[.logEmpty] }
        } catch is CancellationError {
        } catch {
            guard !Task.isCancelled else { return }
            live = false
            note = texts.format(.loadFailed, texts.loadProblem(error))
        }
    }
}

/// The log's text: selectable, in SF Mono, without wrapping. It stays at the end while the
/// reader is there, and keeps its place when the reader scrolled up.
private struct LogTextView: NSViewRepresentable {
    let text: String
    let dimmed: Bool
    let fontSize: CGFloat

    func makeNSView(context: Context) -> NSScrollView {
        let scroll = NSTextView.scrollableTextView()
        scroll.drawsBackground = false
        scroll.hasHorizontalScroller = true
        scroll.autohidesScrollers = true
        let view = scroll.documentView as! NSTextView
        view.isEditable = false
        view.isSelectable = true
        view.drawsBackground = false
        view.isRichText = false
        view.textContainerInset = NSSize(width: 12, height: 0)
        view.isHorizontallyResizable = true
        view.maxSize = NSSize(width: CGFloat.greatestFiniteMagnitude, height: CGFloat.greatestFiniteMagnitude)
        view.textContainer?.widthTracksTextView = false
        view.textContainer?.containerSize = NSSize(width: CGFloat.greatestFiniteMagnitude, height: CGFloat.greatestFiniteMagnitude)
        return scroll
    }

    func updateNSView(_ scroll: NSScrollView, context: Context) {
        guard let view = scroll.documentView as? NSTextView else { return }
        let font = NSFont.monospacedSystemFont(ofSize: fontSize, weight: .regular)
        let color = dimmed ? Palette.nsPair(Tokens.Light.textTertiary, Tokens.Dark.textTertiary)
                           : Palette.nsPair(Tokens.Light.text, Tokens.Dark.text)
        guard view.string != text || view.font != font || dimmed != context.coordinator.dimmed else { return }
        context.coordinator.dimmed = dimmed
        let visible = scroll.contentView.bounds
        let atEnd = visible.maxY >= view.frame.height - 24
        view.string = text
        view.font = font
        view.textColor = color
        if atEnd { view.scrollToEndOfDocument(nil) }
    }

    func makeCoordinator() -> Coordinator { Coordinator() }

    final class Coordinator {
        var dimmed = false
    }
}
