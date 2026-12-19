import PCNKit
import SwiftUI

/// The "Details" toggle of a job and, once opened, what the job uses and how long it would take
/// on each device. Closed it is one small button; with nothing to show it is not there at all.
struct JobDetailsView: View {
    let job: Job
    @Environment(NetworkModel.self) private var model
    @Environment(\.texts) private var texts
    @State private var open = AppLaunch.opensDetails

    var body: some View {
        if let details = texts.details(job, device: model.devices.first { $0.name == job.device }) {
            VStack(alignment: .leading, spacing: 6) {
                Button { open.toggle() } label: {
                    HStack(spacing: 4) {
                        Text(texts[.details]).scaled(12)
                        Image(systemName: "chevron.right")
                            .scaled(9, .semibold)
                            .rotationEffect(.degrees(open ? 90 : 0))
                    }
                    .foregroundStyle(Palette.tertiaryText)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityValue(Text(open ? "expanded" : "collapsed"))
                if open { content(details) }
            }
        }
    }

    @ViewBuilder private func content(_ details: JobDetails) -> some View {
        if let usage = details.usage {
            VStack(alignment: .leading, spacing: 2) {
                Caption(texts[.detailsUsage])
                Text(usage).scaled(12.5).foregroundStyle(Palette.text).monospacedDigit()
            }
        }
        if !details.comparison.isEmpty {
            VStack(alignment: .leading, spacing: 3) {
                Caption(texts[.detailsCompared])
                Grid(alignment: .leading, horizontalSpacing: 14, verticalSpacing: 3) {
                    ForEach(details.comparison) { line in
                        GridRow {
                            Line(line.device, size: 12, weight: line.own ? .semibold : .regular,
                                 color: line.own ? Palette.text : Palette.secondaryText, mono: true)
                            Line(line.time, size: 12, color: line.own ? Palette.text : Palette.secondaryText)
                            Line(line.note ?? "", size: 12, color: Palette.tertiaryText, hover: line.note)
                        }
                    }
                }
            }
        }
    }
}
