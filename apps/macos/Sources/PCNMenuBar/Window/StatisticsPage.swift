import PCNKit
import SwiftUI

/// How much the devices were used today, in the last days or ever: jobs, compute time and what
/// came of them, over time, per device and per project.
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
        let devices: Stats
        let projects: Stats
    }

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
                                      day: Calendar.days(in: data.zone).startOfDay(for: context.date))) {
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
            let stats = try await data.statistics(span, now: .now)
            // Another span was chosen meanwhile: its own answer follows.
            guard !Task.isCancelled else { return }
            loaded = Loaded(span: span, devices: stats.devices, projects: stats.projects)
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
            let statistics = Statistics.build(loaded.span, devices: loaded.devices, projects: loaded.projects,
                                              devices: model.devices, now: now, zone: data.zone)
            VStack(alignment: .leading, spacing: Ui.gap) {
                FigureCards(figures: figures(statistics), width: width)
                Card(spacing: 14) { chart(statistics) }
                WeightedColumns(weights: [1, 1], spacing: Ui.gap) {
                    Card(spacing: 14) {
                        usage(texts[.devices], statistics.devices, statistics) { Palette.device($0.color, device: $0.name) }
                            filter: { HistoryFilter(device: $0.name, range: HistoryRange(statistics.span)) }
                    }
                    Card(spacing: 14) {
                        usage(texts[.navProjects], statistics.projects, statistics) { _ in Palette.secondaryText }
                            filter: { HistoryFilter(project: $0.name, range: HistoryRange(statistics.span)) }
                    }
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
                     detail: success.failed == 0 ? texts[.kpiNoneFailed] : texts.format(.kpiFailed, String(success.failed)),
                     detailColor: success.failed > 0 ? Palette.failure : Palette.tertiaryText))
        if let saved = model.saved {
            figures.append(Figure(title: texts[.kpiFaster], value: texts.length(saved.time), detail: texts[.kpiFasterDetail]))
        }
        return figures
    }

    @ViewBuilder private func chart(_ model: StatisticsModel) -> some View {
        HStack(spacing: 14) {
            Line(texts.statisticsTitle(model), weight: .medium, color: Palette.secondaryText)
            if let busiest = texts.busiest(model) {
                Line(busiest, size: 12, color: Palette.tertiaryText)
            }
            Spacer(minLength: 12)
            StackedBars.legend(model.chart)
        }
        StackedBars(chart: model.chart, unit: model.unit)
    }

    /// The rows of one kind; past eight the rest is only counted.
    @ViewBuilder private func usage(_ title: String, _ rows: [Usage], _ model: StatisticsModel,
                                    color: @escaping (Usage) -> Color, filter: @escaping (Usage) -> HistoryFilter) -> some View {
        Line(title, weight: .medium, color: Palette.secondaryText)
        if rows.isEmpty {
            Line(texts[.kpiNoJobs], size: 12.5, color: Palette.tertiaryText)
        }
        ForEach(rows.prefix(8)) { row in
            let content = UsageRow(usage: row, detail: texts.usageDetail(row, model), color: color(row))
            // An unused device has no runs to show, so its row is no button.
            if row.jobs > 0 {
                Button { window.showHistory(filter(row)) } label: { content }
                    .buttonStyle(RowStyle(vertical: 6))
                    .padding(.horizontal, -6)
                    .padding(.vertical, -6)
                    .help(texts[.statsShowRuns])
            } else {
                content
            }
        }
        if rows.count > 8 {
            Line(texts.moreRows(rows.count - 8), size: 12, color: Palette.tertiaryText)
        }
    }
}

/// A device or project: how many jobs and how long, and below it its share as a bar.
private struct UsageRow: View {
    let usage: Usage
    let detail: String
    let color: Color
    @Environment(\.texts) private var texts

    var body: some View {
        VStack(alignment: .leading, spacing: 7) {
            HStack(spacing: 8) {
                NameLine(name: usage.name, size: 12.5, detail: detail, detailSize: 12)
                Spacer(minLength: 6)
                if usage.jobs > 0 {
                    Line(texts.jobCount(usage.jobs) + Texts.separator + texts.length(usage.compute), size: 12.5)
                        .fixedSize()
                }
            }
            HStack(spacing: 10) {
                Capsule()
                    .fill(Palette.selection)
                    .frame(height: 6)
                    .overlay(alignment: .leading) {
                        GeometryReader { geometry in
                            if usage.share > 0 {
                                Capsule().fill(color).frame(width: max(6, geometry.size.width * usage.share))
                            }
                        }
                    }
                Text(texts.percent(usage.share * 100))
                    .scaled(12)
                    .foregroundStyle(Palette.tertiaryText)
                    .frame(minWidth: 40, alignment: .trailing)
            }
        }
        .accessibilityElement(children: .combine)
    }
}
