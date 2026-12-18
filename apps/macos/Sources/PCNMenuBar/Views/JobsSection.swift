import PCNKit
import SwiftUI

/// Running jobs with their elapsed time, then the queue.
struct JobsSection: View {
    @Environment(NetworkModel.self) private var model

    /// Long lists would make the window grow past the screen; the rest is summarised.
    private let visibleRows = 4

    var body: some View {
        let running = model.runningJobs
        let queued = model.queuedJobs
        VStack(alignment: .leading, spacing: 0) {
            if running.isEmpty && queued.isEmpty {
                SectionHeader(title: "Jobs")
                Text("Nothing running or waiting.")
                    .font(.system(size: 12))
                    .foregroundStyle(.secondary)
                    .padding(.horizontal, Metrics.inset)
                    .padding(.vertical, 4)
            }
            if !running.isEmpty {
                SectionHeader(title: "Running", detail: running.count.formatted())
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
                SectionHeader(title: "Queue", detail: queued.count.formatted())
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
    let job: Job
    let now: Date

    /// Expected time left; negative once the job runs longer than the hub expected.
    private var remaining: TimeInterval? { job.remaining(at: now) }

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
            RowIcon(systemName: JobKind.symbol(job.spec.kind), tint: Palette.computing)
            VStack(alignment: .leading, spacing: 2) {
                Text(job.spec.name)
                    .font(.system(size: 13))
                    .lineLimit(1)
                Text(location)
                    .font(.system(size: 11))
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
            }
            Spacer(minLength: 8)
            VStack(alignment: .trailing, spacing: 2) {
                Group {
                    if let elapsed = job.elapsed(at: now) {
                        Text(Format.clock(elapsed))
                    } else {
                        Text("Preparing")
                    }
                }
                .font(.system(size: 13))
                .monospacedDigit()
                Group {
                    if let remaining, remaining > 0 {
                        Text("about \(Format.minutes(remaining)) left")
                    } else if remaining != nil {
                        Text("longer than expected")
                    } else if let timeout = job.spec.timeout {
                        Text("limit \(Format.length(timeout))")
                    }
                }
                .font(.system(size: 11))
                .foregroundStyle(.secondary)
                .monospacedDigit()
            }
        }
    }

    private var location: String {
        guard let device = job.device else { return job.spec.project }
        return String(localized: "\(job.spec.project) on \(device)")
    }
}

private struct QueuedJobRow: View {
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
                Text(job.spec.name)
                    .font(.system(size: 13))
                    .lineLimit(1)
                Text(detail)
                    .font(.system(size: 11))
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
            }
            Spacer(minLength: 8)
            if let created = job.created {
                Text(Format.span(now.timeIntervalSince(created)))
                    .font(.system(size: 11))
                    .foregroundStyle(.secondary)
                    .monospacedDigit()
                    .accessibilityLabel(Text("waiting \(Format.span(now.timeIntervalSince(created)))"))
            }
        }
    }

    private var detail: String {
        job.spec.gpu ? String(localized: "\(job.spec.project) · needs a GPU") : job.spec.project
    }
}

/// When the job would be done on each device, as the hub expects it. The devices that cannot
/// take the job say why in the tooltip.
private struct OutlookLine: View {
    let job: Job

    var body: some View {
        if let outlook = job.outlook {
            Text(Format.outlook(outlook))
                .font(.system(size: 11))
                .foregroundStyle(.tertiary)
                .lineLimit(2)
                .fixedSize(horizontal: false, vertical: true)
                .padding(.leading, Metrics.iconSize + 10)
                .help(Format.unavailableReasons(outlook))
        }
    }
}

private struct MoreRow: View {
    let hidden: Int

    var body: some View {
        if hidden > 0 {
            Text("\(hidden) more")
                .font(.system(size: 11))
                .foregroundStyle(.tertiary)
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
