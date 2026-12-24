import PCNKit
import SwiftUI

/// How much was computed today, in the last days or ever and what came of it, over time and per
/// device, and every project with its runs, how many succeed and how long they take where.
struct StatisticsScreen: View {
    @Environment(NetworkModel.self) private var model
    @Environment(PageData.self) private var data
    @Environment(WindowState.self) private var window
    @Environment(\.texts) private var texts
    @State private var span: StatisticsSpan = .sevenDays
    @State private var loaded: Loaded?
    @State private var failure: String?
    @State private var width: CGFloat = 0

    /// An answer with the span it is for: while the next one loads, the page keeps showing this one.
    private struct Loaded {
        let span: StatisticsSpan
        let stats: Stats
        let jobs: [Job]
    }

    /// Below this width of the page the projects show without the fastest device.
    private static let narrowWidth: CGFloat = 640 - 2 * Ui.pagePadding
    private static let mostRows = 8

    var body: some View {
        PageFrame(title: texts[.navStatistics]) {
            Picker(texts[.navStatistics], selection: $span) {
                ForEach(StatisticsSpan.allCases, id: \.self) { Text(texts.spanName($0)).tag($0) }
            }
            .pickerStyle(.segmented)
            .labelsHidden()
            .fixedSize()
        } content: {
            // After midnight the day is new.
            TimelineView(.periodic(from: .now, by: 60)) { context in
                page(now: context.date)
                    .task(id: LoadKey(span: span, revision: data.revision,
                                      day: Zones.day(context.date, zone: data.zone).start)) {
                        await reload()
                    }
            }
            .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
        }
    }

    private struct LoadKey: Hashable {
        let span: StatisticsSpan
        let revision: Int
        let day: Date
    }

    private func reload() async {
        let span = span
        do {
            let now = Date.now
            async let stats = data.statistics(span, now: now)
            async let jobs = data.allJobs(since: HistoryFilter.since(span, now: now, zone: data.zone))
            let answer = Loaded(span: span, stats: try await stats, jobs: try await jobs)
            // Another span was chosen meanwhile: its own answer follows.
            guard !Task.isCancelled else { return }
            loaded = answer
            failure = nil
        } catch is CancellationError {
        } catch {
            guard !Task.isCancelled else { return }
            failure = texts.loadProblem(error)
        }
    }

    @ViewBuilder private func page(now: Date) -> some View {
        if let failure {
            FailureLine(message: failure) { data.invalidate() }
        } else if let loaded {
            let statistics = Statistics.build(loaded.span, stats: loaded.stats, devices: model.devices, now: now, zone: data.zone)
            VStack(alignment: .leading, spacing: 28) {
                FigureRow(figures: figures(statistics), width: width)
                PageSection(texts.statisticsTitle(statistics)) {
                    if let busiest = texts.busiest(statistics) { Line(busiest, color: Palette.secondaryText) }
                } content: {
                    ComputeBars(chart: statistics.chart, unit: statistics.unit)
                        .padding(.top, 14)
                }
                PageSection(texts[.statsDeviceTime]) {
                    VStack(alignment: .leading, spacing: 0) { devices(statistics) }
                        .padding(.top, 6)
                }
                PageSection(texts[.deviceProjects]) {
                    ProjectTable(jobs: loaded.jobs, span: loaded.span, narrow: width > 0 && width < Self.narrowWidth, now: now)
                }
            }
        } else {
            // The first answer takes a moment; the page keeps its place.
            Color.clear.frame(height: 1)
        }
    }

    private func figures(_ model: StatisticsModel) -> [Figure] {
        let none = texts[.kpiNoJobs]
        var figures = [
            Figure(title: texts[.jobs], value: model.jobs.formatted(.number.locale(texts.locale)), detail: texts.jobsDetail(model)),
            Figure(title: texts[.kpiComputed], value: model.compute > 0 ? texts.length(model.compute) : "–",
                   detail: model.jobs > 0 ? texts.format(.statsPerJob, texts.length(model.compute / Double(model.jobs))) : none),
        ]
        let success = model.success
        figures.append(success.counted == 0
            ? Figure(title: texts[.kpiSucceeded], value: "–", detail: none)
            : Figure(title: texts[.kpiSucceeded], value: texts.percent(Double(success.succeeded) / Double(success.counted) * 100),
                     detail: success.failed == 0 ? texts[.kpiNoneFailed] : texts.format(.kpiFailed, String(success.failed))))
        if let saved = model.saved {
            figures.append(Figure(title: texts[.kpiFaster], value: texts.length(saved.time), detail: texts[.kpiFasterDetail]))
        }
        return figures
    }

    /// One line per device: its share as a bar, how long and how many jobs. Past eight the rest is only counted.
    @ViewBuilder private func devices(_ model: StatisticsModel) -> some View {
        if model.devices.isEmpty { Line(texts[.kpiNoJobs], color: Palette.secondaryText) }
        let most = model.devices.map(\.share).max() ?? 0
        ForEach(model.devices.prefix(Self.mostRows)) { usage in
            let row = UsageRow(usage: usage, length: most > 0 ? usage.share / most : 0, detail: texts.usageDetail(usage, model))
            // An unused device has no runs to show, so its row is no button.
            if usage.jobs > 0 {
                Button { window.showHistory(HistoryFilter(device: usage.name, range: HistoryRange(model.span))) } label: { row }
                    .buttonStyle(RowStyle(vertical: 4))
                    .padding(.horizontal, -6)
            } else {
                row.padding(.vertical, 4)
            }
        }
        if model.devices.count > Self.mostRows {
            Line(texts.moreRows(model.devices.count - Self.mostRows), size: 12, color: Palette.secondaryText)
        }
    }
}

/// A bar for a share from 0 to 1 of the width it is given.
private struct ShareBar: View {
    let share: Double

    var body: some View {
        GeometryReader { geometry in
            RoundedRectangle(cornerRadius: 3, style: .continuous)
                .fill(Palette.accent)
                .frame(width: max(3, geometry.size.width * min(max(share, 0), 1)))
        }
        .frame(height: 8)
        .accessibilityHidden(true)
    }
}

/// A device: its share of the compute time as a bar, how long it computed and how many jobs.
private struct UsageRow: View {
    let usage: Usage
    /// Of the bar, where 1 is the device that computed most.
    let length: Double
    let detail: String
    @Environment(\.texts) private var texts
    @Environment(\.fontScale) private var scale

    var body: some View {
        HStack(spacing: 14) {
            Line(usage.name, color: usage.jobs > 0 ? Palette.text : Palette.secondaryText, mono: true)
                .frame(width: 160 * scale, alignment: .leading)
            if usage.share > 0 { ShareBar(share: length) } else { Spacer(minLength: 0) }
            Line(words, color: Palette.secondaryText, hover: detail)
                .frame(width: 200 * scale, alignment: .trailing)
        }
        .frame(height: 24 * scale)
        .accessibilityElement(children: .combine)
    }

    private var words: String {
        guard usage.jobs > 0 else { return texts[.statsUnused] }
        return [texts.length(usage.compute), texts.jobCount(usage.jobs), texts.percent(usage.share * 100)].joined(separator: Texts.separator)
    }
}

// MARK: Projects

/// Every project with its runs in the span; a click opens how long it takes on each device and its last runs.
private struct ProjectTable: View {
    let jobs: [Job]
    let span: StatisticsSpan
    let narrow: Bool
    let now: Date
    @Environment(WindowState.self) private var window
    @Environment(\.texts) private var texts

    var body: some View {
        let projects = ProjectsPage.build(jobs: jobs)
        if projects.isEmpty {
            Line(texts[.statsProjectsEmpty], color: Palette.secondaryText)
                .padding(.top, 12)
        } else {
            ProjectColumns(arrow: nil, narrow: narrow) { column in
                Line(texts[column.title], size: 12, color: Palette.secondaryText)
            }
            .padding(.top, 8)
            .padding(.bottom, 6)
            ForEach(projects) { project in
                let open = window.openProjects.contains(project.project)
                Hairline()
                Button { window.openProjects.formSymmetricDifference([project.project]) } label: {
                    ProjectColumns(arrow: open, narrow: narrow) { cell($0, project) }
                }
                .buttonStyle(RowStyle(vertical: 8))
                .padding(.horizontal, -6)
                .padding(.vertical, 1)
                .accessibilityValue(Text(open ? "expanded" : "collapsed"))
                if open { ProjectDetails(project: project, span: span, now: now) }
            }
            // More runs than one page holds: say that the figures come from the newest ones.
            if jobs.count >= PageData.mostJobs {
                Wrapping(texts.format(.projectsNewest, String(jobs.count)))
                    .padding(.top, 10)
            }
        }
    }

    @ViewBuilder private func cell(_ column: ProjectColumn, _ project: ProjectSummary) -> some View {
        switch column {
        case .project:
            Line(project.project, mono: true)
        case .runs:
            words(project.runs.formatted(.number.locale(texts.locale)))
        case .success:
            words(project.successShare.map { texts.percent($0 * 100) },
                  hover: project.failed > 0 ? texts.format(.kpiFailed, String(project.failed)) : nil)
        case .typical:
            words(project.typical.map(texts.length), hover: project.compared)
        case .fastest:
            if let device = project.fastest { Line(device, color: Palette.secondaryText, mono: true) } else { words(nil) }
        case .lastRun:
            words(project.lastActivity.map { texts.dateAndTime($0, now: now) })
        }
    }

    private func words(_ text: String?, hover: String? = nil) -> some View {
        Line(text ?? "–", color: Palette.secondaryText, hover: hover)
    }
}

private enum ProjectColumn: CaseIterable {
    case project, runs, success, typical, fastest, lastRun

    var title: TextKey {
        switch self {
        case .project: .columnProject
        case .runs: .statsRuns
        case .success: .statsSuccess
        case .typical: .statsTypical
        case .fastest: .statsFastest
        case .lastRun: .statsLastRun
        }
    }

    /// Its share of the width.
    var weight: CGFloat {
        switch self {
        case .project: 2.4
        case .runs: 0.8
        case .success: 0.9
        case .typical, .fastest: 1.3
        case .lastRun: 1.4
        }
    }
}

/// A line of the projects' table, with an arrow in front that says whether the row is open.
private struct ProjectColumns<Cell: View>: View {
    /// Nil for the line of the titles, which opens nothing.
    let arrow: Bool?
    let narrow: Bool
    @ViewBuilder let cell: (ProjectColumn) -> Cell
    @Environment(\.fontScale) private var scale

    var body: some View {
        let columns = ProjectColumn.allCases.filter { !narrow || $0 != .fastest }
        HStack(spacing: 12) {
            Image(systemName: "chevron.right")
                .scaled(9, .semibold)
                .foregroundStyle(Palette.secondaryText)
                .rotationEffect(.degrees(arrow == true ? 90 : 0))
                .opacity(arrow == nil ? 0 : 1)
                .frame(width: 12 * scale)
                .accessibilityHidden(true)
            WeightedColumns(weights: columns.map(\.weight)) {
                ForEach(columns, id: \.self) { cell($0) }
            }
        }
    }
}

/// Under an open project: how long its most compared job takes on each device, and its last runs.
private struct ProjectDetails: View {
    let project: ProjectSummary
    let span: StatisticsSpan
    let now: Date
    @Environment(WindowState.self) private var window
    @Environment(\.texts) private var texts
    @Environment(\.fontScale) private var scale

    var body: some View {
        WeightedColumns(weights: [1, 1], spacing: 40) {
            medians
            lastRuns
        }
        .padding(EdgeInsets(top: 4, leading: 24 * scale, bottom: 16, trailing: 0))
    }

    private var medians: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Line(texts[.projectsMedian], size: 12, color: Palette.secondaryText)
                    .fixedSize()
                if let job = project.compared { Line(job, size: 12, color: Palette.secondaryText, mono: true) }
            }
            if project.medianByDevice.isEmpty { Line("–", color: Palette.secondaryText) }
            let most = project.medianByDevice.map(\.time).max() ?? 0
            ForEach(project.medianByDevice, id: \.device) { median in
                HStack(spacing: 10) {
                    Line(median.device, weight: project.fastest == median.device ? .semibold : .regular, mono: true)
                        .frame(width: 110 * scale, alignment: .leading)
                    ShareBar(share: most > 0 ? median.time / most : 0)
                    Line(texts.length(median.time), color: Palette.secondaryText)
                        .frame(width: 90 * scale, alignment: .trailing)
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .topLeading)
    }

    private var lastRuns: some View {
        VStack(alignment: .leading, spacing: 0) {
            Line(texts[.projectsLastRuns], size: 12, color: Palette.secondaryText)
                .padding(.bottom, 2)
            ForEach(project.lastRuns) { run in
                JobRow(job: run, detail: texts.place(run), trailing: run.finished.map { texts.dateAndTime($0, now: now) } ?? "")
            }
            Button(texts[.statsShowRuns]) {
                window.showHistory(HistoryFilter(project: project.project, range: HistoryRange(span)))
            }
            .buttonStyle(ShapeButtonStyle(kind: .quiet))
            .padding(EdgeInsets(top: 2, leading: -12, bottom: 0, trailing: 0))
        }
        .frame(maxWidth: .infinity, alignment: .topLeading)
    }
}
