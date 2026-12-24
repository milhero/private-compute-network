import PCNKit
import SwiftUI

/// The first page: in one sentence whether all is well, what failed, what each device does, what
/// waits and where to, and the day so far. A click on a job opens its log beside the page.
struct NowScreen: View {
    @Environment(NetworkModel.self) private var model
    @Environment(PageData.self) private var data
    @Environment(SettingsStore.self) private var store
    @Environment(\.texts) private var texts
    @State private var earlier: [Job] = []
    /// Whether `earlier` holds all of today's jobs, so they can be counted.
    @State private var complete = false
    @State private var problem: String?
    @State private var width: CGFloat = 0

    private static let most = 1000
    /// Below this width of the page the bars are short and the times when waiting jobs end are left out.
    private static let narrowWidth: CGFloat = 720 - 2 * Ui.pagePadding

    var body: some View {
        // Clocks and progress move on every second.
        TimelineView(.periodic(from: .now, by: 1)) { context in
            let now = context.date
            let state = model.state
            let page = Now.build(state, earlier: earlier, complete: complete, settled: store.settings.settled, now: now, zone: data.zone)
            PageFrame(title: texts.headline(page, state)) {
                Line(texts.summary(page, state), color: Palette.secondaryText)
            } controls: {
                EmptyView()
            } content: {
                sections(page, state, now: now)
                    .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
            }
            // After midnight "today" is a new day.
            .task(id: LoadKey(revision: data.revision, day: Zones.day(now, zone: data.zone).start)) { await reload() }
        }
    }

    private struct LoadKey: Hashable {
        let revision: Int
        let day: Date
    }

    private func sections(_ page: NowModel, _ state: NetworkState, now: Date) -> some View {
        let narrow = width > 0 && width < Self.narrowWidth
        // Without the hub nobody knows what waits; the title says so already.
        let known = state.connection == .connected && state.hubReachable
        return VStack(alignment: .leading, spacing: 28) {
            if !page.failures.isEmpty {
                FailuresCard(jobs: page.failures, now: now)
            }
            PageSection(texts[.devices]) {
                DeviceLanes(devices: page.devices, state: state, narrow: narrow, now: now)
            }
            if known || !page.queue.isEmpty {
                PageSection(texts[.queue]) {
                    if !page.queue.isEmpty {
                        Line(page.queue.count.formatted(.number.locale(texts.locale)), color: Palette.secondaryText)
                    }
                } content: {
                    QueueList(queue: page.queue, narrow: narrow, now: now)
                }
            }
            PageSection(texts[.periodToday]) {
                TodayTimeline(earlier: earlier, problem: problem)
                    .padding(.top, 12)
            }
        }
    }

    private func reload() async {
        // From a day earlier: a job started before midnight can end today, and a failure stays open for a day.
        let since = Zones.day(.now, zone: data.zone).start.addingTimeInterval(-86_400)
        do {
            earlier = try await data.jobs(JobQuery(since: since, limit: Self.most))
            complete = earlier.count < Self.most
            problem = nil
        } catch is CancellationError {
        } catch {
            complete = false
            problem = texts.loadProblem(error)
        }
    }
}

// MARK: What failed

/// The failed jobs nobody has looked after yet: their log, or settled.
private struct FailuresCard: View {
    let jobs: [Job]
    let now: Date
    @Environment(SettingsStore.self) private var store
    @Environment(WindowState.self) private var window
    @Environment(\.texts) private var texts
    @Environment(\.fontScale) private var scale

    private static let shown = 3

    var body: some View {
        Card(spacing: 0, padding: EdgeInsets(top: 6, leading: 16, bottom: 6, trailing: 10)) {
            ForEach(jobs.prefix(Self.shown)) { job in
                if job.id != jobs.first?.id { Hairline() }
                row(job)
            }
            if jobs.count > 1 {
                Hairline()
                HStack(spacing: 12) {
                    if jobs.count > Self.shown {
                        Line(texts.moreRows(jobs.count - Self.shown), color: Palette.secondaryText)
                    }
                    Spacer(minLength: 0)
                    Button(texts[.nowSettleAll]) { settle(jobs.map(\.id)) }
                        .buttonStyle(ShapeButtonStyle(kind: .quiet))
                }
                .padding(.top, 4)
            }
        }
    }

    private func row(_ job: Job) -> some View {
        HStack(spacing: 10) {
            StateMark(.failed)
            NameLine(name: Texts.jobTitle(job), weight: .semibold, detail: texts.failureDetail(job, now: now), spacing: 10)
            Spacer(minLength: 0)
            Button(texts[.nowViewLog]) { window.openLog(job) }
                .buttonStyle(ShapeButtonStyle())
            Button(texts[.nowSettle]) { settle([job.id]) }
                .buttonStyle(ShapeButtonStyle(kind: .quiet))
                .help(texts[.nowSettleDetail])
        }
        .frame(minHeight: 40 * scale)
    }

    private func settle(_ ids: [String]) { store.settings.settle(ids) }
}

// MARK: What each device does

/// One lane per device: its name, and beside it the jobs it runs or what it does instead.
private struct DeviceLanes: View {
    let devices: [NowDevice]
    let state: NetworkState
    let narrow: Bool
    let now: Date
    @Environment(\.texts) private var texts
    @Environment(\.fontScale) private var scale

    var body: some View {
        if state.connection == .notConfigured(.ready) {
            Button(texts[.setUp]) { Services.setUp() }
                .buttonStyle(ShapeButtonStyle(kind: .accent))
                .padding(.top, 12)
        } else if devices.isEmpty {
            Wrapping(texts.noDevices(state), size: 13)
                .padding(.top, 12)
        } else {
            ForEach(devices) { device in
                if device.id != devices.first?.id { Hairline() }
                DeviceLane(device: device, nameWidth: nameWidth, narrow: narrow, now: now)
            }
        }
    }

    /// The names share a column, as wide as the longest one needs.
    private var nameWidth: CGFloat {
        let longest = devices.map(\.device.name.count).max() ?? 0
        return min(max(CGFloat(longest) * 8 + 34, 120), 240) * scale
    }
}

private struct DeviceLane: View {
    let device: NowDevice
    let nameWidth: CGFloat
    let narrow: Bool
    let now: Date
    @Environment(NetworkModel.self) private var model
    @Environment(WindowState.self) private var window
    @Environment(\.texts) private var texts
    @Environment(\.fontScale) private var scale

    var body: some View {
        HStack(alignment: .top, spacing: 8) {
            Button { window.showDevice(device.device.name) } label: {
                VStack(alignment: .leading, spacing: 2) {
                    Marked(mark: Mark(device.state), text: device.device.name, weight: .semibold, color: Palette.text, mono: true)
                    if let until = texts.extensionMark(device.device, now: now) {
                        Marked(mark: .special, text: until, size: 12, color: Palette.attention)
                            .help(texts.extensionNote(device.device, now: now) ?? "")
                    }
                }
                .padding(.vertical, 7)
                .frame(minHeight: Ui.rowHeight * scale)
            }
            .buttonStyle(RowStyle(vertical: 0))
            .frame(width: nameWidth)
            .padding(.leading, -6)
            // A job's row has a little air above it; the name stands on the same line.
            .padding(.top, device.jobs.isEmpty ? 0 : JobRowAir.vertical)
            VStack(alignment: .leading, spacing: 0) {
                ForEach(device.jobs) { RunningRow(running: $0, narrow: narrow, now: now) }
                if device.jobs.isEmpty {
                    let status = texts.deviceStatus(device.device, jobs: model.jobs, now: now)
                    Line(status, color: Palette.secondaryText, hover: status)
                        .frame(minHeight: Ui.rowHeight * scale)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .padding(.vertical, 4)
    }
}

/// A running job: how far it is and when it will be done.
private struct RunningRow: View {
    let running: RunningJob
    let narrow: Bool
    let now: Date
    @Environment(\.texts) private var texts
    @Environment(\.fontScale) private var scale

    var body: some View {
        let job = running.job
        JobLine(job: job) {
            HStack(spacing: 14) {
                NameLine(name: Texts.jobTitle(job), weight: .semibold, detail: job.spec.project, detailMono: true)
                    .frame(maxWidth: .infinity, alignment: .leading)
                JobProgress(share: running.progress)
                    .frame(width: narrow ? 72 : 160)
                Line(time, color: running.overrun ? Palette.attention : Palette.secondaryText,
                     hover: texts.runningNote(job, now: now))
                    .frame(width: (narrow ? 140 : 170) * scale, alignment: .trailing)
            }
        } action: {
            EmptyView()
        } menu: {
            CancelItem(job: job)
        }
        .accessibilityElement(children: .contain)
    }

    private var time: String {
        running.overrun ? texts[.longerThanExpected]
            : texts.doneBy(running, now: now, withDelay: !narrow) ?? texts.runningJobClock(running.job, now: now)
    }
}

/// How far a job is, in the accent on a quiet track. Without a forecast the system's moving bar says
/// that something is going on.
private struct JobProgress: View {
    /// From 0 to 1, or nil when nobody knows how long the job takes.
    let share: Double?
    private static let thickness: CGFloat = 6

    var body: some View {
        if let share {
            Capsule()
                .fill(Palette.selection)
                .overlay(alignment: .leading) {
                    GeometryReader { geometry in
                        Capsule()
                            .fill(Palette.accent)
                            .frame(width: max(Self.thickness, geometry.size.width * min(max(share, 0), 1)))
                    }
                }
                .frame(height: Self.thickness)
                .accessibilityElement()
                .accessibilityValue(Text(share.formatted(.percent.precision(.fractionLength(0)))))
        } else {
            ProgressView().progressViewStyle(.linear).tint(Palette.accent)
        }
    }
}

// MARK: What waits

/// The waiting jobs in the hub's order; from ten on they are read by project.
private struct QueueList: View {
    let queue: [QueuedJob]
    let narrow: Bool
    let now: Date
    @Environment(\.texts) private var texts
    @State private var all = false

    private static let shown = 8
    private static let groupFrom = 10

    var body: some View {
        if queue.isEmpty {
            Wrapping(texts[.queueEmpty], size: 13)
                .padding(.top, 12)
        } else if queue.count < Self.groupFrom {
            rows(visible, withProject: true)
        } else {
            ForEach(projects) { project in
                HStack(spacing: 8) {
                    Line(project.name, weight: .semibold, mono: true)
                    Line(project.waiting.formatted(.number.locale(texts.locale)), color: Palette.secondaryText)
                }
                .padding(EdgeInsets(top: 12, leading: 0, bottom: 6, trailing: 0))
                rows(project.jobs, withProject: false)
            }
        }
        if queue.count > Self.shown {
            Button(all ? texts[.queueShowLess] : texts.format(.queueShowMore, String(queue.count - Self.shown))) { all.toggle() }
                .buttonStyle(ShapeButtonStyle(kind: .quiet))
                .padding(EdgeInsets(top: 4, leading: -12, bottom: 0, trailing: 0))
        }
    }

    private var visible: [QueuedJob] { all ? queue : Array(queue.prefix(Self.shown)) }

    private struct Project: Identifiable {
        let name: String
        /// All its waiting jobs, and those that are shown.
        let waiting: Int
        let jobs: [QueuedJob]
        var id: String { name }
    }

    /// The shown jobs by project, in the order each project first appears.
    private var projects: [Project] {
        var order: [String] = []
        for waiting in visible where !order.contains(waiting.job.spec.project) { order.append(waiting.job.spec.project) }
        return order.map { name in
            Project(name: name, waiting: queue.count(where: { $0.job.spec.project == name }),
                    jobs: visible.filter { $0.job.spec.project == name })
        }
    }

    private func rows(_ jobs: [QueuedJob], withProject: Bool) -> some View {
        ForEach(jobs) { waiting in
            if waiting.id != jobs.first?.id { Hairline() }
            WaitingRow(waiting: waiting, withProject: withProject, narrow: narrow, now: now)
        }
    }
}

/// A waiting job: its place, why it waits or where it is meant to run, and the button to decide that.
private struct WaitingRow: View {
    let waiting: QueuedJob
    let withProject: Bool
    let narrow: Bool
    let now: Date
    @Environment(NetworkModel.self) private var model
    @Environment(\.texts) private var texts
    @Environment(\.fontScale) private var scale
    @State private var assigning = false
    /// Why the hub refused a change, until the next try.
    @State private var refused: String?

    var body: some View {
        let job = waiting.job
        JobLine(job: job) {
            HStack(spacing: 12) {
                Line(waiting.number.formatted(.number.locale(texts.locale)), color: Palette.secondaryText)
                    .frame(width: 22 * scale, alignment: .leading)
                WeightedColumns(weights: [2, 3], spacing: 12) {
                    NameLine(name: Texts.jobTitle(job), weight: .semibold, detail: withProject ? job.spec.project : nil, detailMono: true)
                    reason
                }
                if !narrow, let done = texts.doneBy(waiting.finish, now: now) {
                    Line(done, color: Palette.secondaryText, hover: texts.jobEstimates(job))
                        .fixedSize()
                }
            }
        } action: {
            Button(texts[.assign]) {
                refused = nil
                assigning = true
            }
            .buttonStyle(ShapeButtonStyle())
            .popover(isPresented: $assigning, arrowEdge: .bottom) {
                AssignPanel(job: job) { assigning = false }
            }
        } menu: {
            let placement = job.placement ?? Placement.none
            Button(texts[placement.first ? .placeNotFirst : .placeFirst]) {
                var changed = placement
                changed.first.toggle()
                place(changed)
            }
            if placement.device != nil || placement.first {
                Button(texts[.placeAutomatic]) { place(.none) }
            }
            Divider()
            CancelItem(job: job)
        }
    }

    @ViewBuilder private var reason: some View {
        let words = refused ?? texts.queueReason(waiting)
        let color = refused != nil ? Palette.failure : waiting.stuck ? Palette.attention : Palette.secondaryText
        if let note = texts.placementNote(waiting.job) {
            let by = waiting.job.placement?.by.map { texts.format(.placedBy, $0) }
            let hand = Marked(mark: .special, text: note, color: Palette.attention)
            if narrow && refused == nil {
                // With little room what a person decided goes first; the reason is then in its help tag.
                hand.help([by, words].compactMap(\.self).joined(separator: "\n"))
            } else {
                HStack(spacing: 10) {
                    hand.help(by ?? "").layoutPriority(1)
                    Line(words, color: color, hover: words)
                }
            }
        } else if waiting.stuck && refused == nil {
            Marked(mark: .special, text: words, color: color).help(words)
        } else {
            Line(words, color: color, hover: words)
        }
    }

    private func place(_ placement: Placement) {
        refused = nil
        Task {
            do {
                try await model.place(job: waiting.job.id, placement)
            } catch {
                refused = texts.format(.assignRefused, texts.loadProblem(error))
                await model.refresh()
            }
        }
    }
}

// MARK: The day

/// Today's jobs on a line per device.
private struct TodayTimeline: View {
    let earlier: [Job]
    let problem: String?
    @Environment(NetworkModel.self) private var model
    @Environment(PageData.self) private var data
    @Environment(WindowState.self) private var window
    @Environment(\.texts) private var texts

    var body: some View {
        // The running bars and the line for now move slowly; twice a minute is enough.
        TimelineView(.periodic(from: .now, by: 30)) { context in
            let now = context.date
            let day = Zones.day(now, zone: data.zone)
            let timeline = Timeline.build(jobs: Now.merged(earlier, model.jobs), devices: model.sortedDevices,
                                          dayStart: day.start, dayEnd: day.end, now: now, zone: data.zone)
            if let problem, model.hubReachable {
                FailureLine(message: problem) { data.invalidate() }
            } else if timeline.rows.isEmpty {
                Line(texts[.recentNone], color: Palette.secondaryText)
            } else {
                TimelineChart(model: timeline, open: { window.openLog($0) })
            }
        }
    }
}

// MARK: Pieces

private enum JobRowAir { static let vertical: CGFloat = 2 }

/// A job's row: a click on it opens the log; its button and a menu stand at the end.
private struct JobLine<Content: View, Action: View, Items: View>: View {
    let job: Job
    @ViewBuilder var content: Content
    @ViewBuilder var action: Action
    @ViewBuilder var menu: Items
    @Environment(WindowState.self) private var window
    @Environment(\.texts) private var texts
    @Environment(\.fontScale) private var scale

    var body: some View {
        HStack(spacing: 4) {
            Button { window.openLog(job) } label: {
                content.frame(minHeight: Ui.rowHeight * scale)
            }
            .buttonStyle(RowStyle(vertical: 0))
            .padding(.leading, -6)
            .accessibilityHint(texts[.nowViewLog])
            action
            Menu {
                Button(texts[.nowViewLog]) { window.openLog(job) }
                menu
            } label: {
                Image(systemName: "ellipsis")
            }
            .menuStyle(.button)
            .menuIndicator(.hidden)
            .buttonStyle(ShapeButtonStyle(kind: .quiet))
            .fixedSize()
            .help(texts[.assignMore])
            .accessibilityLabel(texts[.assignMore])
        }
        .padding(.vertical, JobRowAir.vertical)
    }
}

private struct CancelItem: View {
    let job: Job
    @Environment(WindowState.self) private var window
    @Environment(\.texts) private var texts

    var body: some View {
        Button(texts[.cancelJob], role: .destructive) { window.cancelling = job }
    }
}
