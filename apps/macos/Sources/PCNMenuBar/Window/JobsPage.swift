import PCNKit
import SwiftUI

/// Running and waiting jobs grouped by device, each with its forecasts, Log and Cancel.
struct JobsScreen: View {
    @Environment(NetworkModel.self) private var model
    @Environment(\.texts) private var texts

    var body: some View {
        PageFrame(title: texts[.jobs]) {
            EmptyView()
        } content: {
            let groups = JobsPage.build(jobs: model.jobs, devices: model.devices)
            VStack(alignment: .leading, spacing: Ui.gap) {
                if groups.isEmpty {
                    // "Nothing running" only when the hub could say so; otherwise why nothing is known.
                    Wrapping(known ? texts[.nothingRunning] : unknown, size: 13)
                }
                ForEach(groups) { group in
                    GroupCard(group: group)
                }
            }
        }
    }

    private var known: Bool { model.connection == .connected && model.hubReachable }

    private var unknown: String {
        texts.headerTitle(connection: model.connection, state: model.menuBarState) + Texts.separator
            + texts.headerSubtitle(connection: model.connection, state: model.menuBarState,
                                   thisMac: model.thisMac, lastHubUpdate: model.lastHubUpdate)
    }
}

/// The jobs of one device, or the ones that wait for a device.
private struct GroupCard: View {
    let group: JobGroup
    @Environment(\.texts) private var texts

    var body: some View {
        Card(spacing: 0, padding: EdgeInsets(top: 14, leading: 18, bottom: 8, trailing: 18)) {
            HStack(spacing: 8) {
                if let device = group.device {
                    Dot(color: Palette.device(group.color, device: device))
                    Line(device, weight: .semibold, mono: true)
                        .frame(maxWidth: 420, alignment: .leading)
                        .fixedSize(horizontal: true, vertical: false)
                } else {
                    Dot(color: Palette.waiting)
                    Line(texts[.waitingForDevice], weight: .semibold)
                }
                Text(group.jobs.count.formatted(.number.locale(texts.locale)))
                    .scaled(12.5)
                    .foregroundStyle(Palette.tertiaryText)
            }
            .padding(.bottom, 8)
            ForEach(Array(group.jobs.enumerated()), id: \.element.id) { index, job in
                if index > 0 { Hairline() }
                JobLine(job: job)
            }
        }
    }
}

private struct JobLine: View {
    let job: Job
    @Environment(WindowState.self) private var window
    @Environment(\.texts) private var texts

    var body: some View {
        HStack(alignment: .center, spacing: 14) {
            VStack(alignment: .leading, spacing: 2) {
                NameLine(name: Texts.jobTitle(job), weight: .semibold, detail: job.spec.project)
                TimelineView(.periodic(from: .now, by: 1)) { context in
                    Line(detail(now: context.date), size: 12,
                         color: job.state == .queued ? Palette.waiting : Palette.secondaryText)
                }
                if let estimates = texts.jobEstimates(job) {
                    Text(estimates)
                        .scaled(12)
                        .foregroundStyle(Palette.tertiaryText)
                        .fixedSize(horizontal: false, vertical: true)
                        .help(texts.jobEstimateReasons(job) ?? "")
                }
                JobDetailsView(job: job).padding(.top, 2)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            TimelineView(.periodic(from: .now, by: 1)) { context in
                Text(clock(now: context.date))
                    .scaled(12.5)
                    .foregroundStyle(Palette.secondaryText)
                    .lineLimit(1)
            }
            .fixedSize()
            HStack(spacing: 4) {
                Button { window.openLog(job) } label: { Label(texts[.log], systemImage: "text.alignleft") }
                    .buttonStyle(ShapeButtonStyle(kind: .quiet))
                Button(texts[.cancelJob]) { window.cancelling = job }
                    .buttonStyle(ShapeButtonStyle(kind: .quiet))
            }
            .fixedSize()
        }
        .padding(.vertical, 8)
    }

    private func detail(now: Date) -> String {
        job.state == .queued
            ? texts.waitingReason(job) ?? texts.stateName(job.state)
            : texts.runningJobDetail(job, now: now) ?? texts.stateName(job.state)
    }

    private func clock(now: Date) -> String {
        job.state == .queued ? texts.queuedJobWaitLabel(job, now: now) ?? "" : texts.runningJobClock(job, now: now)
    }
}
