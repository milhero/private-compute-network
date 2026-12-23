import PCNKit
import SwiftUI

/// Every run, newest first, filtered by project, device, state and time, in numbered pages. Above the table the timeline of one chosen day. A click opens the log.
struct HistoryScreen: View {
    @Environment(NetworkModel.self) private var model
    @Environment(PageData.self) private var data
    @Environment(WindowState.self) private var window
    @Environment(\.texts) private var texts
    /// Every row the hub gave so far; the table shows the open page of them.
    @State private var rows: [HistoryRow] = []
    @State private var number = 1
    @State private var next: String?
    @State private var loading = false
    @State private var failure: String?
    @State private var generation = 0
    @State private var projects: Set<String> = []
    @State private var day = Date.now
    @State private var timeline: TimelineModel?
    @State private var dayFailure: String?
    /// Beside an open log there is room for half the page: the filters take two rows, and the table
    /// keeps the columns that tell the runs apart. The rest is in the log's details.
    @State private var narrow = false

    private var filter: HistoryFilter { window.historyFilter }

    /// As many as fit in the window at its first size, with the page numbers below them.
    private static let pageSize = 15
    /// The most rows the hub gives at once; one answer is enough to number the pages.
    private static let chunk = 1000
    private static let states: [JobState] = [.succeeded, .failed, .cancelled, .timedOut, .lost, .running, .queued]
    private nonisolated static let narrowWidth: CGFloat = 640

    var body: some View {
        ScrollViewReader { scroll in
            PageFrame(title: texts[.navHistory]) {
                EmptyView()
            } content: {
                VStack(alignment: .leading, spacing: Ui.gap) {
                    dayCard
                    filters.id(Self.top)
                    table { open($0, scroll) }
                }
            }
        }
        .onGeometryChange(for: Bool.self) { $0.size.width < Self.narrowWidth } action: { narrow = $1 }
        .task(id: filter) { restart() }
        .task(id: DayKey(day: dayStart, revision: data.revision)) { await loadDay() }
        .onChange(of: data.revision) {
            // A finished job: the table loads again only on its first page, so reading is not interrupted.
            if number == 1 { restart() }
        }
    }

    /// Where a turned page starts to read.
    private static let top = "filters"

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
        @Bindable var window = window
        let layout = narrow ? AnyLayout(VStackLayout(alignment: .leading, spacing: 10)) : AnyLayout(HStackLayout(spacing: 10))
        return layout {
            HStack(spacing: 10) {
                Picker(texts[.columnProject], selection: $window.historyFilter.project) {
                    Text(texts[.filterAllProjects]).tag(String?.none)
                    ForEach(projectChoices, id: \.self) { Text($0).tag(String?.some($0)) }
                }
                .frame(maxWidth: 260)
                .fixedSize()
                Picker(texts[.columnDevice], selection: $window.historyFilter.device) {
                    Text(texts[.filterAllDevices]).tag(String?.none)
                    ForEach(deviceChoices, id: \.self) { Text($0).tag(String?.some($0)) }
                }
                .frame(maxWidth: 260)
                .fixedSize()
            }
            HStack(spacing: 10) {
                Picker(texts[.columnStatus], selection: $window.historyFilter.state) {
                    Text(texts[.filterAllStates]).tag(JobState?.none)
                    ForEach(Self.states, id: \.self) { Text(texts.stateName($0)).tag(JobState?.some($0)) }
                }
                .fixedSize()
                Picker(texts[.columnStart], selection: $window.historyFilter.range) {
                    Text(texts[.rangeToday]).tag(HistoryRange.today)
                    Text(texts[.rangeThreeDays]).tag(HistoryRange.threeDays)
                    Text(texts[.rangeWeek]).tag(HistoryRange.week)
                    Text(texts[.rangeMonth]).tag(HistoryRange.month)
                    Text(texts[.rangeAll]).tag(HistoryRange.all)
                }
                .fixedSize()
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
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

    private func table(_ open: @escaping (Int) -> Void) -> some View {
        Card(spacing: 0, padding: EdgeInsets(top: 10, leading: 18, bottom: 12, trailing: 18)) {
            WeightedColumns(weights: TableRow.weights(narrow: narrow)) {
                ForEach(headers, id: \.self) { title in
                    Line(title, size: 12, weight: .medium, color: Palette.tertiaryText)
                }
            }
            .padding(.top, 4)
            .padding(.bottom, 8)
            ForEach(rows.dropFirst((number - 1) * Self.pageSize).prefix(Self.pageSize)) { row in
                Hairline()
                TableRow(row: row, narrow: narrow)
            }
            if let failure {
                FailureLine(message: failure) { restart() }.padding(.top, 10)
            } else if rows.isEmpty && !loading {
                Hairline()
                Line(texts[.historyEmpty], size: 12.5, color: Palette.tertiaryText)
                    .frame(maxWidth: .infinity)
                    .padding(.top, 28)
                    .padding(.bottom, 24)
            }
            PagerView(page: number, size: Self.pageSize, rows: rows.count, more: next != nil, narrow: narrow, open: open)
        }
    }

    private var headers: [String] {
        narrow ? [texts[.columnJob], texts[.columnDevice], texts[.columnStart], texts[.columnStatus]]
            : [texts[.columnJob], texts[.columnProject], texts[.columnDevice], texts[.columnStart],
               texts[.columnDuration], texts[.columnStatus]]
    }

    /// The rows on screen stay until the new ones are there, so the table does not blink.
    private func restart() {
        generation += 1
        next = nil
        loading = false
        loadRows()
    }

    /// Turns to a page and back to the top of the table; past the last known row the hub is asked for more.
    private func open(_ wanted: Int, _ scroll: ScrollViewProxy) {
        if wanted > Pages.count(rows: rows.count, size: Self.pageSize), next != nil {
            loadRows { open(wanted, scroll) }
            return
        }
        number = min(max(wanted, 1), Pages.count(rows: rows.count, size: Self.pageSize))
        scroll.scrollTo(Self.top, anchor: .top)
    }

    /// The newest rows, or with `then` the ones after the last known.
    private func loadRows(then: (() -> Void)? = nil) {
        guard !loading else { return }
        loading = true
        let mine = generation
        let query = filter.query(now: .now, zone: data.zone, before: then == nil ? nil : next, pageSize: Self.chunk)
        Task {
            do {
                let page = try await data.backend.jobs(query)
                guard mine == generation else { return }
                for job in page where !job.spec.project.isEmpty { projects.insert(job.spec.project) }
                rows = (then == nil ? [] : rows) + HistoryPage.rows(page, now: .now)
                if then == nil { number = 1 }
                next = HistoryPage.nextBefore(page, pageSize: Self.chunk)
                failure = nil
            } catch {
                guard mine == generation else { return }
                // A failure to load more leaves the page that is being read.
                if then == nil {
                    rows = []
                    number = 1
                }
                failure = texts.loadProblem(error)
            }
            loading = false
            if failure == nil { then?() }
        }
    }
}

private struct TableRow: View {
    let row: HistoryRow
    let narrow: Bool
    @Environment(WindowState.self) private var window
    @Environment(\.texts) private var texts
    @Environment(\.accent) private var accent

    static func weights(narrow: Bool) -> [CGFloat] {
        narrow ? [2, 1, 1.8, 2] : [2, 1.4, 1.2, 1.4, 0.9, 1.2]
    }

    var body: some View {
        let job = row.job
        Button { window.openLog(job) } label: {
            WeightedColumns(weights: Self.weights(narrow: narrow)) {
                Line(Texts.jobTitle(job), size: 12.5, mono: true)
                if !narrow { Line(job.spec.project, size: 12.5, color: Palette.secondaryText, hover: job.spec.project) }
                Line(job.device ?? "–", size: 12.5, color: Palette.secondaryText, mono: true)
                Line(row.start.map { texts.dateAndTime($0, now: .now) } ?? "–", size: 12.5, color: Palette.secondaryText)
                if !narrow { Line(row.duration.map(texts.length) ?? "–", size: 12.5, color: Palette.secondaryText) }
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
