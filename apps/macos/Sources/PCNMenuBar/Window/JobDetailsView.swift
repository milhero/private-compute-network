import PCNKit
import SwiftUI

/// The "Details" toggle of a job and, once opened, what the job uses and how long it would take
/// on each device. Closed it is one small button; with nothing to show it is not there at all.
struct JobDetailsView: View {
    let job: Job
    @Environment(NetworkModel.self) private var model
    @Environment(WindowState.self) private var window
    @Environment(\.texts) private var texts

    var body: some View {
        if let details = texts.details(job, device: model.devices.first { $0.name == job.device }) {
            VStack(alignment: .leading, spacing: 6) {
                Button { window.openDetails.formSymmetricDifference([job.id]) } label: {
                    HStack(spacing: 4) {
                        Text(texts[.details]).scaled(12)
                        Image(systemName: "chevron.right")
                            .scaled(9, .semibold)
                            .rotationEffect(.degrees(open ? 90 : 0))
                    }
                    .foregroundStyle(Palette.secondaryText)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityValue(Text(open ? "expanded" : "collapsed"))
                if open { content(details) }
            }
        }
    }

    /// Started with every job's details open, a click closes them.
    private var open: Bool { window.openDetails.contains(job.id) != AppLaunch.opensDetails }

    @ViewBuilder private func content(_ details: JobDetails) -> some View {
        figure(.detailsUsage, details.usage)
        figure(.detailsNeeds, details.needs)
        if !details.comparison.isEmpty {
            VStack(alignment: .leading, spacing: 3) {
                Caption(texts[.detailsCompared])
                Grid(alignment: .leadingFirstTextBaseline, horizontalSpacing: 14, verticalSpacing: 3) {
                    ForEach(details.comparison) { line in
                        GridRow {
                            Line(line.device, size: 12, weight: line.own ? .semibold : .regular,
                                 color: line.own ? Palette.text : Palette.secondaryText, mono: true)
                            Line(line.time, size: 12, color: line.own ? Palette.text : Palette.secondaryText)
                            // What is usual on the own device is worth a second line.
                            if line.own {
                                Wrapping(line.note ?? "")
                            } else {
                                Line(line.note ?? "", size: 12, color: Palette.secondaryText, hover: line.note)
                            }
                        }
                    }
                }
            }
        }
    }

    @ViewBuilder private func figure(_ title: TextKey, _ value: String?) -> some View {
        if let value {
            VStack(alignment: .leading, spacing: 2) {
                Caption(texts[title])
                Text(value).scaled(13).foregroundStyle(Palette.text).monospacedDigit()
            }
        }
    }
}
