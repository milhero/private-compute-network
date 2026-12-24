import PCNKit
import SwiftUI

/// Running jobs with their elapsed time, then the queue.
struct JobsSection: View {
    @Environment(NetworkModel.self) private var model
    @Environment(\.texts) private var texts

    /// Long lists would make the window grow past the screen; the rest is summarised.
    private let visibleRows = 4

    var body: some View {
        let running = model.runningJobs
        let queued = model.queuedJobs
        VStack(alignment: .leading, spacing: 0) {
            if running.isEmpty && queued.isEmpty {
                SectionHeader(title: texts[.jobs])
                Text(texts[.nowNothingRuns])
                    .font(.system(size: 12))
                    .foregroundStyle(.secondary)
                    .padding(.horizontal, Metrics.inset)
                    .padding(.vertical, 4)
            }
            if !running.isEmpty {
                SectionHeader(title: texts[.running], detail: String(running.count))
                // Ticks once a second while the window is open, so elapsed times stay live.
                TimelineView(.periodic(from: .now, by: 1)) { context in
                    VStack(spacing: 0) {
                        ForEach(running.prefix(visibleRows)) { job in
                            RunningJobRow(job: job, now: context.date)
                        }
                    }
                }
                MoreRow(hidden: running.count - visibleRows)
            }
            if !queued.isEmpty {
                SectionHeader(title: texts[.queue], detail: String(queued.count))
                TimelineView(.periodic(from: .now, by: 1)) { context in
                    VStack(spacing: 0) {
                        ForEach(queued.prefix(visibleRows)) { job in
                            QueuedJobRow(job: job, now: context.date)
                        }
                    }
                }
                MoreRow(hidden: queued.count - visibleRows)
            }
        }
    }
}

private struct RunningJobRow: View {
    @Environment(\.texts) private var texts
    let job: Job
    let now: Date

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            row
            OutlookLine(job: job)
        }
        .padding(.horizontal, Metrics.inset)
        .padding(.vertical, 4)
        .accessibilityElement(children: .combine)
    }

    private var row: some View {
        HStack(spacing: 10) {
            RowIcon(systemName: JobKind.symbol(job.spec.kind), tint: Palette.accent)
            VStack(alignment: .leading, spacing: 2) {
                Text(Texts.jobTitle(job))
                    .font(.system(size: 13, design: .monospaced))
                    .lineLimit(1)
                Text(texts.runningJobLocation(job))
                    .font(.system(size: 11))
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
            }
            Spacer(minLength: 8)
            VStack(alignment: .trailing, spacing: 2) {
                Text(texts.runningJobClock(job, now: now))
                    .font(.system(size: 13))
                    .monospacedDigit()
                if let detail = texts.runningJobDetail(job, now: now) {
                    Text(detail)
                        .font(.system(size: 11))
                        .foregroundStyle(.secondary)
                        .monospacedDigit()
                }
            }
        }
    }
}

private struct QueuedJobRow: View {
    @Environment(\.texts) private var texts
    let job: Job
    let now: Date

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            row
            OutlookLine(job: job)
        }
        .padding(.horizontal, Metrics.inset)
        .padding(.vertical, 4)
        .accessibilityElement(children: .combine)
    }

    private var row: some View {
        HStack(spacing: 10) {
            RowIcon(systemName: JobKind.symbol(job.spec.kind))
            VStack(alignment: .leading, spacing: 2) {
                Text(Texts.jobTitle(job))
                    .font(.system(size: 13, design: .monospaced))
                    .lineLimit(1)
                Text(texts.queuedJobDetail(job))
                    .font(.system(size: 11))
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
                if let note = texts.placementNote(job) {
                    HStack(spacing: 6) {
                        StateMark(.special)
                        Text(note)
                            .font(.system(size: 11))
                            .foregroundStyle(Palette.attention)
                            .lineLimit(1)
                    }
                }
            }
            Spacer(minLength: 8)
            if let created = job.created {
                Text(texts.span(now.timeIntervalSince(created)))
                    .font(.system(size: 11))
                    .foregroundStyle(.secondary)
                    .monospacedDigit()
                    .accessibilityLabel(Text(texts.queuedJobWaitLabel(job, now: now) ?? ""))
            }
        }
    }
}

/// When the job would be done on each device, as the hub expects it. The devices that cannot
/// take the job say why in the tooltip.
private struct OutlookLine: View {
    @Environment(\.texts) private var texts
    let job: Job

    var body: some View {
        if let estimates = texts.jobEstimates(job) {
            Text(estimates)
                .font(.system(size: 11))
                .foregroundStyle(.secondary)
                .lineLimit(2)
                .fixedSize(horizontal: false, vertical: true)
                .padding(.leading, Metrics.iconSize + 10)
                .help(texts.jobEstimateReasons(job) ?? "")
        }
    }
}

private struct MoreRow: View {
    @Environment(\.texts) private var texts
    let hidden: Int

    var body: some View {
        if hidden > 0 {
            Text(texts.moreRows(hidden))
                .font(.system(size: 11))
                .foregroundStyle(.secondary)
                .padding(.leading, Metrics.inset + Metrics.iconSize + 10)
                .padding(.vertical, 2)
        }
    }
}

enum JobKind {
    static func symbol(_ kind: String) -> String {
        switch kind {
        case "test": "checklist"
        case "build": "hammer"
        case "video": "film"
        default: "shippingbox"
        }
    }
}
