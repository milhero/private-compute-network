import PCNKit
import SwiftUI

/// Every run, newest first, filtered by project, device, state and time, loaded a page at a time
/// while scrolling. Above the table the timeline of one chosen day. A click opens the log.
struct HistoryScreen: View {
    @Environment(NetworkModel.self) private var model
    @Environment(PageData.self) private var data
    @Environment(WindowState.self) private var window
    @Environment(\.texts) private var texts
    @State private var filter = HistoryFilter.standard
    @State private var rows: [HistoryRow] = []
    @State private var next: String?
    @State private var loading = false
    @State private var failure: String?
    @State private var generation = 0
    @State private var projects: Set<String> = []
    @State private var day = Date.now
    @State private var timeline: TimelineModel?
    @State private var dayFailure: String?
    @State private var atTop = true

    private static let pageSize = 50
    private static let states: [JobState] = [.succeeded, .failed, .cancelled, .timedOut, .lost, .running, .queued]
    private static let weights: [CGFloat] = [2, 1.4, 1.2, 1.4, 0.9, 1.2]

    var body: some View {
        PageFrame(title: texts[.navHistory]) {
            EmptyView()
        } content: {
            VStack(alignment: .leading, spacing: Ui.gap) {
                dayCard
                filters
                table
            }
        }
        .onScrollGeometryChange(for: Bool.self) { $0.contentOffset.y < 40 } action: { atTop = $1 }
        .task(id: filter) { restart() }
        .task(id: DayKey(day: dayStart, revision: data.revision)) { await loadDay() }
        .onChange(of: data.revision) {
            // A finished job: the table loads again only while it is scrolled to the top, so reading is not interrupted.
            if atTop { restart() }
        }
    }

    private struct DayKey: Hashable {
        let day: Date
        let revision: Int
    }

    // MARK: The day

    private var calendar: Calendar { Calendar.days(in: data.zone) }
    private var dayStart: Date { calendar.startOfDay(for: day) }

    private var dayCard: some View {
        Card {
            HStack(spacing: 10) {
                Line(calendar.isDateInToday(day) ? texts[.timelineToday] : texts.format(.timelineDay, texts.day(day)),
                     weight: .medium, color: Palette.secondaryText)
                Line(texts[.timelineHint], size: 12, color: Palette.tertiaryText)
                Spacer(minLength: 12)
                DatePicker(texts[.timelineToday], selection: $day, in: ...Date.now, displayedComponents: .date)
                    .datePickerStyle(.stepperField)
                    .labelsHidden()
                    .environment(\.locale, texts.locale)
                    .environment(\.timeZone, data.zone)
                    .fixedSize()
            }
            if let dayFailure {
                FailureLine(message: dayFailure) { data.invalidate() }
            } else if let timeline, !timeline.rows.isEmpty {
                TimelineChart(model: timeline, open: { window.openLog($0) })
            } else if timeline != nil {
                Wrapping(model.connection == .connected
                         ? texts[.noDevices]
                         : texts.headerTitle(connection: model.connection, state: model.menuBarState))
            }
        }
    }

    private func loadDay() async {
        let from = dayStart
        let to = calendar.date(byAdding: .day, value: 1, to: from) ?? from.addingTimeInterval(86_400)
        do {
            // From a day earlier: a job started the evening before that ran into this day belongs on it.
            let jobs = try await data.jobs(JobQuery(since: from.addingTimeInterval(-86_400), until: to, limit: 1000))
            timeline = Timeline.build(jobs: jobs, devices: model.devices, dayStart: from, dayEnd: to, now: .now, zone: data.zone)
            dayFailure = nil
        } catch is CancellationError {
        } catch {
            dayFailure = texts.loadProblem(error)
        }
    }

    // MARK: Filters

    private var filters: some View {
        HStack(spacing: 10) {
            Picker(texts[.columnProject], selection: $filter.project) {
                Text(texts[.filterAllProjects]).tag(String?.none)
                ForEach(projectChoices, id: \.self) { Text($0).tag(String?.some($0)) }
            }
            .frame(maxWidth: 260)
            .fixedSize()
            Picker(texts[.columnDevice], selection: $filter.device) {
                Text(texts[.filterAllDevices]).tag(String?.none)
                ForEach(deviceChoices, id: \.self) { Text($0).tag(String?.some($0)) }
            }
            .frame(maxWidth: 260)
            .fixedSize()
            Picker(texts[.columnStatus], selection: $filter.state) {
                Text(texts[.filterAllStates]).tag(JobState?.none)
                ForEach(Self.states, id: \.self) { Text(texts.stateName($0)).tag(JobState?.some($0)) }
            }
            .fixedSize()
            Picker(texts[.columnStart], selection: $filter.range) {
                Text(texts[.rangeToday]).tag(HistoryRange.today)
                Text(texts[.rangeWeek]).tag(HistoryRange.week)
                Text(texts[.rangeMonth]).tag(HistoryRange.month)
                Text(texts[.rangeAll]).tag(HistoryRange.all)
            }
            .fixedSize()
            Spacer(minLength: 0)
        }
        .labelsHidden()
        .pickerStyle(.menu)
    }

    /// Projects seen so far; the chosen one stays in the list.
    private var projectChoices: [String] {
        var names = projects
        for job in model.jobs where !job.spec.project.isEmpty { names.insert(job.spec.project) }
        if let chosen = filter.project { names.insert(chosen) }
        return names.sorted { $0.localizedCaseInsensitiveCompare($1) == .orderedAscending }
    }

    /// Devices of the network; a chosen one that is gone stays, so the filter keeps working.
    private var deviceChoices: [String] {
        var names = Set(model.devices.map(\.name))
        if let chosen = filter.device { names.insert(chosen) }
        return names.sorted { $0.localizedCaseInsensitiveCompare($1) == .orderedAscending }
    }

    // MARK: The table

    private var table: some View {
        Card(spacing: 0, padding: EdgeInsets(top: 10, leading: 18, bottom: 12, trailing: 18)) {
            WeightedColumns(weights: Self.weights) {
                ForEach(headers, id: \.self) { title in
                    Line(title, size: 12, weight: .medium, color: Palette.tertiaryText)
                }
            }
            .padding(.top, 4)
            .padding(.bottom, 8)
            LazyVStack(spacing: 0) {
                ForEach(rows) { row in
                    Hairline()
                    TableRow(row: row, weights: Self.weights)
                        .onAppear { if row.id == rows.last?.id { loadPage() } }
                }
            }
            if let failure {
                FailureLine(message: failure) { restart() }.padding(.top, 10)
            } else if rows.isEmpty && !loading {
                Line(texts[.historyEmpty], size: 12.5, color: Palette.tertiaryText)
                    .padding(.top, 12)
                    .padding(.bottom, 6)
            }
            if next != nil {
                Button(texts[.loadMore]) { loadPage() }
                    .buttonStyle(ShapeButtonStyle(kind: .quiet))
                    .frame(maxWidth: .infinity)
                    .padding(.top, 10)
            }
        }
    }

    private var headers: [String] {
        [texts[.columnJob], texts[.columnProject], texts[.columnDevice], texts[.columnStart],
         texts[.columnDuration], texts[.columnStatus]]
    }

    private func restart() {
        generation += 1
        rows = []
        next = nil
        loading = false
        failure = nil
        loadPage(first: true)
    }

    private func loadPage(first: Bool = false) {
        guard !loading, first || next != nil else { return }
        loading = true
        let mine = generation
        let query = filter.query(now: .now, zone: data.zone, before: first ? nil : next, pageSize: Self.pageSize)
        Task {
            do {
                let page = try await data.backend.jobs(query)
                guard mine == generation else { return }
                for job in page where !job.spec.project.isEmpty { projects.insert(job.spec.project) }
                rows += HistoryPage.rows(page, now: .now)
                next = HistoryPage.nextBefore(page, pageSize: Self.pageSize)
                failure = nil
            } catch {
                guard mine == generation else { return }
                failure = texts.loadProblem(error)
            }
            loading = false
        }
    }
}

private struct TableRow: View {
    let row: HistoryRow
    let weights: [CGFloat]
    @Environment(WindowState.self) private var window
    @Environment(\.texts) private var texts
    @Environment(\.accent) private var accent

    var body: some View {
        let job = row.job
        Button { window.openLog(job) } label: {
            WeightedColumns(weights: weights) {
                Line(Texts.jobTitle(job), size: 12.5, mono: true)
                Line(job.spec.project, size: 12.5, color: Palette.secondaryText, hover: job.spec.project)
                Line(job.device ?? "–", size: 12.5, color: Palette.secondaryText, mono: true)
                Line(row.start.map(texts.dateAndTime) ?? "–", size: 12.5, color: Palette.secondaryText)
                Line(row.duration.map(texts.length) ?? "–", size: 12.5, color: Palette.secondaryText)
                HStack(spacing: 7) {
                    Dot(color: Palette.color(for: job.state, accent: accent))
                    Line(texts.stateName(job.state), size: 12.5)
                }
            }
        }
        .buttonStyle(RowStyle(vertical: 7))
        .padding(.horizontal, -6)
        .help(job.error ?? "")
        .accessibilityLabel(Texts.jobName(job))
    }
}
