import PCNKit
import SwiftUI

/// The overview: figures for today, the week or the month, what runs now and what comes next,
/// compute time per device, today's activity and the last finished jobs.
struct OverviewScreen: View {
    @Environment(NetworkModel.self) private var model
    @Environment(PageData.self) private var data
    @Environment(WindowState.self) private var window
    @Environment(\.texts) private var texts
    @Environment(\.accent) private var accent
    @State private var period: Period = .today
    @State private var stats: (current: Stats, previous: Stats)?
    @State private var loaded: [Job] = []
    @State private var failure: String?
    @State private var width: CGFloat = 0

    var body: some View {
        PageFrame(title: texts[.navOverview]) {
            Picker(texts[.navOverview], selection: $period) {
                Text(texts[.periodToday]).tag(Period.today)
                Text(texts[.periodWeek]).tag(Period.week)
                Text(texts[.periodMonth]).tag(Period.month)
            }
            .pickerStyle(.segmented)
            .labelsHidden()
            .fixedSize()
        } content: {
            // The line for now and the figures move on twice a minute; after midnight the day is new.
            TimelineView(.periodic(from: .now, by: 30)) { context in
                page(now: context.date)
                    .task(id: LoadKey(period: period, revision: data.revision,
                                      day: Calendar.days(in: data.zone).startOfDay(for: context.date))) {
                        await reload()
                    }
            }
            .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
        }
    }

    private struct LoadKey: Hashable {
        let period: Period
        let revision: Int
        let day: Date
    }

    private func reload() async {
        let now = Date.now
        let day = PeriodRange.for(.today, now: now, zone: data.zone)
        do {
            let figures = try await data.stats(period, now: now)
            // From a day earlier: a job started before midnight that ran into today is on today's timeline too.
            let today = try await data.jobs(JobQuery(since: day.from.addingTimeInterval(-86_400), limit: 1000))
            let latest = try await data.jobs(JobQuery(limit: 20))
            stats = figures
            loaded = today + latest
            failure = nil
        } catch is CancellationError {
        } catch {
            failure = texts.loadProblem(error)
        }
    }

    /// The live jobs win over the loaded ones: they are newer.
    private var jobs: [Job] {
        var byID: [String: Job] = [:]
        for job in loaded { byID[job.id] = job }
        for job in model.jobs { byID[job.id] = job }
        return Array(byID.values)
    }

    private func overview(_ jobs: [Job], now: Date) -> OverviewModel {
        Overview.build(current: stats?.current ?? Stats(), previous: stats?.previous ?? Stats(),
                       jobs: jobs, devices: model.devices, now: now)
    }

    private func page(now: Date) -> some View {
        let jobs = jobs
        let model = overview(jobs, now: now)
        return VStack(alignment: .leading, spacing: Ui.gap) {
            Figures(model: model, period: period, failure: failure, width: width) { data.invalidate() }
            WeightedColumns(weights: [1.1, 1], spacing: Ui.gap) {
                Card { RunningCard() }
                Card(spacing: 14) { chart(model) }
            }
            WeightedColumns(weights: [2, 1], spacing: Ui.gap) {
                Card(spacing: 14) { timeline(jobs, now: now) }
                Card(spacing: 2) { recent(model, now: now) }
            }
        }
    }

    @ViewBuilder private func chart(_ model: OverviewModel) -> some View {
        let title: TextKey = switch period {
        case .today: .chartToday
        case .week: .chartWeek
        case .month: .chartMonth
        }
        HStack {
            Line(texts[title], weight: .medium, color: Palette.secondaryText)
            Spacer(minLength: 12)
            if failure == nil { StackedBars.legend(model.chart) }
        }
        if let failure {
            // Not "no jobs": the figures could not be loaded. The retry sits with the figures above.
            Wrapping(texts.format(.loadFailed, failure)).padding(.top, 12)
        } else {
            StackedBars(chart: model.chart, month: period == .month)
        }
    }

    @ViewBuilder private func timeline(_ jobs: [Job], now: Date) -> some View {
        HStack {
            Line(texts[.timelineToday], weight: .medium, color: Palette.secondaryText)
            Spacer(minLength: 12)
            Line(texts[.timelineHint], size: 12, color: Palette.tertiaryText)
        }
        let day = PeriodRange.for(.today, now: now, zone: data.zone)
        let timeline = Timeline.build(jobs: jobs, devices: self.model.devices, dayStart: day.from, dayEnd: day.to,
                                      now: now, zone: data.zone)
        if timeline.rows.isEmpty {
            // Without devices (the agent is not running or nothing is set up) an empty frame says nothing.
            Wrapping(self.model.connection == .connected
                     ? texts[.noDevices]
                     : texts.headerTitle(connection: self.model.connection, state: self.model.menuBarState))
                .padding(.top, 12)
        } else {
            TimelineChart(model: timeline, open: { window.showLog($0) })
        }
    }

    @ViewBuilder private func recent(_ model: OverviewModel, now: Date) -> some View {
        Line(texts[.recent], weight: .medium, color: Palette.secondaryText)
            .padding(.bottom, 8)
        if model.recent.isEmpty {
            // Without the loaded list, "no finished jobs" would not be true.
            if let failure {
                Wrapping(texts.format(.loadFailed, failure))
            } else {
                Line(texts[.recentNone], size: 12.5, color: Palette.tertiaryText)
            }
        }
        ForEach(model.recent) { job in
            JobRow(job: job, dot: Palette.color(for: job.state, accent: accent), detail: job.spec.project,
                   trailing: job.finished.map { texts.finishedAt($0, now: now) } ?? "")
                .help(texts.stateName(job.state))
        }
    }
}

/// The figures side by side; in two rows when the window is too narrow for their values.
private struct Figures: View {
    let model: OverviewModel
    let period: Period
    let failure: String?
    let width: CGFloat
    let retry: () -> Void
    @Environment(\.texts) private var texts

    var body: some View {
        if let failure {
            FailureLine(message: failure, retry: retry)
        } else {
            let cards = figures
            let all = cards.count
            let columns = width > 0 && (width - CGFloat(all - 1) * Ui.gap) / CGFloat(all) < 200 ? (all + 1) / 2 : all
            Grid(horizontalSpacing: Ui.gap, verticalSpacing: Ui.gap) {
                ForEach(Array(stride(from: 0, to: all, by: columns)), id: \.self) { start in
                    GridRow {
                        ForEach(start..<min(start + columns, all), id: \.self) { index in
                            Card(spacing: 4) { cards[index].view }
                        }
                    }
                }
            }
        }
    }

    private struct Figure {
        let title: String
        let value: String
        let detail: String
        var detailColor: Color = Palette.tertiaryText

        @MainActor var view: some View {
            Group {
                Line(title, color: Palette.secondaryText)
                Text(value).scaled(26, .semibold).foregroundStyle(Palette.text).lineLimit(1).minimumScaleFactor(0.6)
                Line(detail, size: 12.5, color: detailColor, hover: detail)
            }
        }
    }

    private var figures: [Figure] {
        let jobsTitle: TextKey = switch period {
        case .today: .kpiJobsToday
        case .week: .kpiJobsWeek
        case .month: .kpiJobsMonth
        }
        let count = model.jobs.count.formatted(.number.locale(texts.locale))
        var figures = [Figure(title: texts[jobsTitle], value: count, detail: texts.delta(model.jobs.delta, period: period))]
        let idle = texts[model.jobs.count > 0 ? .kpiNoneFinished : .kpiNoJobs]
        if model.compute.total > 0 {
            figures.append(Figure(title: texts[.kpiComputed], value: texts.length(model.compute.total),
                                  detail: model.compute.perDevice.map { $0.device + " " + texts.length($0.time) }
                                      .joined(separator: Texts.separator)))
        } else {
            figures.append(Figure(title: texts[.kpiComputed], value: "–", detail: idle))
        }
        let success = model.success
        if success.counted == 0 {
            figures.append(Figure(title: texts[.kpiSucceeded], value: "–", detail: idle))
        } else {
            figures.append(Figure(
                title: texts[.kpiSucceeded],
                value: texts.format(.kpiSucceededOf, String(success.succeeded), String(success.counted)),
                detail: success.failed == 0 ? texts[.kpiNoneFailed] : texts.format(.kpiFailed, String(success.failed)),
                detailColor: success.failed > 0 ? Palette.failure : Palette.tertiaryText))
        }
        if let saved = model.saved {
            figures.append(Figure(title: texts[.kpiFaster], value: texts.length(saved.time), detail: texts[.kpiFasterDetail]))
        }
        return figures
    }
}

/// What runs now, with its progress, log and cancel, and what comes next. The clocks move on
/// every second.
private struct RunningCard: View {
    @Environment(NetworkModel.self) private var model
    @Environment(\.texts) private var texts

    var body: some View {
        TimelineView(.periodic(from: .now, by: 1)) { context in
            let now = context.date
            let overview = Overview.build(current: Stats(), previous: Stats(), jobs: model.jobs, devices: model.devices, now: now)
            VStack(alignment: .leading, spacing: 10) {
                running(overview, now: now)
                next(overview, now: now)
            }
        }
    }

    private var known: Bool { model.connection == .connected && model.hubReachable }

    @ViewBuilder private func running(_ overview: OverviewModel, now: Date) -> some View {
        if let first = overview.running.first {
            Line(texts[.runningNow], weight: .medium, color: Palette.secondaryText)
            RunningJobView(running: first, now: now)
            ForEach(overview.running.dropFirst().prefix(3)) { other in
                JobRow(job: other.job, dot: Palette.device(other.color, device: other.job.device ?? ""),
                       detail: other.job.device ?? "", trailing: texts.runningJobClock(other.job, now: now))
            }
            if overview.running.count > 4 {
                Line(texts.moreRows(overview.running.count - 4), size: 12, color: Palette.tertiaryText)
            }
        } else if !known && overview.next.isEmpty {
            // "Nothing running" only when the hub could say so; otherwise why nothing is known.
            Line(texts.headerTitle(connection: model.connection, state: model.menuBarState), size: 15, weight: .semibold)
            Wrapping(texts.headerSubtitle(connection: model.connection, state: model.menuBarState,
                                          thisMac: model.thisMac, lastHubUpdate: model.lastHubUpdate), size: 12.5)
            if model.connection == .notConfigured(.ready) {
                Button(texts[.setUp]) { Services.setUp() }
                    .buttonStyle(ShapeButtonStyle(kind: .accent))
                    .padding(.top, 4)
            }
        } else {
            Line(texts[.runningNothing], size: 15, weight: .semibold)
            if overview.next.isEmpty {
                Line(texts[.queueEmpty], size: 12.5, color: Palette.tertiaryText)
            }
        }
    }

    @ViewBuilder private func next(_ overview: OverviewModel, now: Date) -> some View {
        if !overview.next.isEmpty {
            Caption(texts[.next]).padding(.top, 8)
            ForEach(overview.next) { job in
                JobRow(job: job, dot: Palette.waiting, detail: job.spec.project,
                       trailing: texts.waitingReason(job) ?? texts.queuedJobWaitLabel(job, now: now) ?? "")
            }
            if overview.waiting > overview.next.count {
                Line(texts.moreRows(overview.waiting - overview.next.count), size: 12, color: Palette.tertiaryText)
            }
        }
    }
}

/// The first running job: device, name, progress, what is left, Log and Cancel.
private struct RunningJobView: View {
    let running: RunningJob
    let now: Date
    @Environment(WindowState.self) private var window
    @Environment(\.texts) private var texts
    @Environment(\.accent) private var accent

    var body: some View {
        let job = running.job
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 7) {
                Dot(color: Palette.device(running.color, device: job.device ?? ""))
                Line(job.device ?? "", size: 12.5, color: Palette.secondaryText, mono: true)
            }
            NameLine(name: Texts.jobTitle(job), size: 16, weight: .semibold,
                     detail: job.spec.project.isEmpty ? nil : texts.format(.forProject, job.spec.project), detailSize: 13)
            HStack(spacing: 12) {
                if let progress = running.progress {
                    ProgressBar(share: progress, color: accent)
                } else {
                    ProgressView().progressViewStyle(.linear).tint(accent)
                }
                Text(running.progress.map { texts.percent($0 * 100) } ?? texts.runningJobClock(job, now: now))
                    .scaled(12.5)
                    .foregroundStyle(Palette.secondaryText)
            }
            Line(texts.runningJobDetail(job, now: now) ?? texts.runningJobClock(job, now: now), size: 12.5,
                 color: running.overrun ? Palette.waiting : Palette.tertiaryText)
            // Its own per job, so an open one closes when another job takes the card.
            JobDetailsView(job: job).id(job.id)
            HStack(spacing: 8) {
                Button { window.showLog(job) } label: { Label(texts[.liveLog], systemImage: "text.alignleft") }
                    .buttonStyle(ShapeButtonStyle())
                Button(texts[.cancelJob]) { window.cancelling = job }
                    .buttonStyle(ShapeButtonStyle(kind: .quiet))
            }
            .padding(.top, 4)
        }
    }
}

/// A job in one line: dot, name, detail, and on the right a short note. A click opens its log.
struct JobRow: View {
    let job: Job
    let dot: Color
    let detail: String
    let trailing: String
    @Environment(WindowState.self) private var window

    var body: some View {
        Button { window.showLog(job) } label: {
            HStack(spacing: 10) {
                Dot(color: dot)
                NameLine(name: Texts.jobTitle(job), size: 12.5, detail: detail, spacing: 10)
                Spacer(minLength: 6)
                Line(trailing, size: 12, color: Palette.tertiaryText, hover: trailing.isEmpty ? nil : trailing)
                    .frame(maxWidth: 220, alignment: .trailing)
                    .fixedSize(horizontal: true, vertical: false)
            }
        }
        .buttonStyle(RowStyle())
        .padding(.horizontal, -6)
        .accessibilityLabel(Texts.jobName(job))
    }
}

/// How far a job is, in the accent on a quiet track.
private struct ProgressBar: View {
    let share: Double
    let color: Color

    var body: some View {
        Capsule()
            .fill(Palette.selection)
            .frame(height: 6)
            .overlay(alignment: .leading) {
                GeometryReader { geometry in
                    Capsule()
                        .fill(color)
                        .frame(width: max(6, geometry.size.width * min(max(share, 0), 1)))
                }
            }
            .accessibilityValue(Text(share.formatted(.percent.precision(.fractionLength(0)))))
    }
}
