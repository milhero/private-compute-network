import Charts
import PCNKit
import SwiftUI

/// One device: what it does and until when it computes, its load over time, what jobs may use,
/// what slows them there, and its last jobs.
struct DeviceScreen: View {
    let name: String
    @Environment(NetworkModel.self) private var model
    @Environment(PageData.self) private var data
    @Environment(WindowState.self) private var window
    @Environment(\.texts) private var texts
    @State private var loaded: Loaded?
    @State private var problem: Problem?
    @State private var jobs: [Job]?
    @State private var width: CGFloat = 0

    private static let mostJobs = 6

    /// An answer with the span it is for: while the next one loads, the page keeps showing this one.
    private struct Loaded {
        let span: DeviceSpan
        let measured: DeviceMeasurements
    }

    private enum Problem {
        /// The agent on this Mac does not know the route yet; asking again changes nothing.
        case agentTooOld
        case failed(String)
    }

    private var device: Device? { model.devices.first { $0.name == name } }

    var body: some View {
        // The curves move on once a minute, and an offline device says since when.
        TimelineView(.periodic(from: .now, by: 60)) { context in
            let now = context.date
            PageFrame(title: name, mono: true) {
                if let device {
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        StateMark(Mark(Sidebar.show(device)))
                        Wrapping(texts.deviceStatusWithRoom(device, jobs: model.jobs, now: now), size: 13)
                    }
                }
            } controls: {
                if let device { DeviceActions(device: device, now: now) }
            } content: {
                VStack(alignment: .leading, spacing: 28) {
                    if let device { page(device, now: now) }
                }
                .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
            }
            .task(id: LoadKey(span: window.deviceSpan, revision: data.revision,
                              minute: Int(now.timeIntervalSinceReferenceDate / 60))) { await reload() }
        }
    }

    private struct LoadKey: Hashable {
        let span: DeviceSpan
        let revision: Int
        let minute: Int
    }

    private func reload() async {
        let span = window.deviceSpan
        async let recent = data.jobs(JobQuery(device: name, limit: Self.mostJobs))
        do {
            let measured = try await data.measurements(name, span)
            guard !Task.isCancelled else { return }
            loaded = Loaded(span: span, measured: measured)
            problem = nil
        } catch is CancellationError {
        } catch {
            guard !Task.isCancelled else { return }
            loaded = nil
            problem = error as? BackendError == .unavailable ? .agentTooOld : .failed(texts.loadProblem(error))
        }
        // The curves already tell when the hub is away; the last jobs then stay as they were.
        if let recent = try? await recent, !Task.isCancelled { jobs = recent }
    }

    @ViewBuilder private func page(_ device: Device, now: Date) -> some View {
        if let note = texts.extensionNote(device, now: now) {
            ExceptionCard(device: device, note: note, now: now)
        }
        let figures = texts.deviceFigures(device)
        if !figures.isEmpty {
            FigureRow(figures: figures.map { Figure(title: $0.title, value: $0.value, detail: $0.detail) }, width: width)
        }
        load(device, now: now)
        let slows = loaded.map { $0.measured.runs > 0 ? texts.deviceSlows(device, $0.measured) : [] } ?? []
        WeightedColumns(weights: [1, 1], spacing: 40) {
            limits(device)
            // What slows jobs shows only once something was measured; its place stays free until then.
            if slows.isEmpty {
                Color.clear.frame(height: 0)
            } else {
                PageSection(texts[.deviceSlows]) {
                    VStack(alignment: .leading, spacing: 8) {
                        ForEach(slows, id: \.self) { Wrapping($0, size: 13, color: Palette.text) }
                    }
                    .padding(.top, 12)
                }
            }
        }
        if let jobs { recentJobs(jobs, now: now) }
    }

    private func load(_ device: Device, now: Date) -> some View {
        @Bindable var window = window
        return PageSection(texts[.deviceLoad]) {
            Picker(texts[.deviceLoad], selection: $window.deviceSpan) {
                ForEach(DeviceSpan.allCases, id: \.self) { Text(texts.spanName($0)).tag($0) }
            }
            .pickerStyle(.segmented)
            .labelsHidden()
            .fixedSize()
        } content: {
            VStack(alignment: .leading, spacing: 24) {
                if let loaded {
                    let curves = DevicePage.curves(loaded.measured, device: device, span: loaded.span, now: now, zone: data.zone)
                    CurveBlock(title: nil, curves: curves, lines: curves.load, range: 0...100, marks: [0, 50, 100], unit: "_percent")
                    if !curves.heat.isEmpty {
                        // Up to 80 °C, and further only when it got hotter.
                        let top = max(80, ((curves.heat.flatMap(\.points).compactMap(\.self).max() ?? 0) / 20).rounded(.up) * 20)
                        CurveBlock(title: texts[.deviceTemperature], curves: curves, lines: curves.heat, range: 20...top,
                                   marks: Array(stride(from: 20, through: top, by: 20)), unit: "_temp")
                    }
                } else if let problem {
                    switch problem {
                    case .agentTooOld: Wrapping(texts[.deviceAgentTooOld], size: 13)
                    case .failed(let message): FailureLine(message: message) { data.invalidate() }
                    }
                }
            }
            .padding(.top, 12)
        }
    }

    private func limits(_ device: Device) -> some View {
        let rows = texts.deviceLimits(device)
        return PageSection(texts[.deviceLimits]) {
            ForEach(rows.indices, id: \.self) { index in
                if index > 0 { Hairline() }
                LimitRow(title: rows[index].title, value: rows[index].value)
            }
        }
    }

    private func recentJobs(_ jobs: [Job], now: Date) -> some View {
        PageSection(texts[.deviceRecentJobs]) {
            Button(texts[.deviceAllJobs]) { window.showHistory(HistoryFilter(device: name, range: .week)) }
                .buttonStyle(ShapeButtonStyle(kind: .quiet))
                // Its words, not its empty surface, end where the rows end.
                .padding(.trailing, -12)
        } content: {
            VStack(alignment: .leading, spacing: 0) {
                if jobs.isEmpty { Line(texts[.kpiNoJobs], color: Palette.secondaryText) }
                ForEach(HistoryPage.rows(jobs, now: now)) { row in
                    let ended = row.job.finished.map { texts.finishedAt($0, now: now) } ?? texts.stateName(row.job.state)
                    JobRow(job: row.job, detail: row.job.spec.project,
                           trailing: [row.duration.map(texts.length), ended].compactMap(\.self).joined(separator: Texts.separator))
                }
            }
            .padding(.top, 4)
        }
    }
}

private struct LimitRow: View {
    let title: String
    let value: String
    @Environment(\.fontScale) private var scale

    var body: some View {
        HStack(spacing: 16) {
            Line(title, color: Palette.secondaryText)
            Spacer(minLength: 0)
            Line(value, hover: value)
        }
        .frame(height: 32 * scale)
        .accessibilityElement(children: .combine)
    }
}

/// Wake, pause or resume the device, and let it compute until a time.
private struct DeviceActions: View {
    let device: Device
    let now: Date
    @Environment(NetworkModel.self) private var model
    @Environment(WindowState.self) private var window
    @Environment(\.texts) private var texts

    var body: some View {
        HStack(spacing: 8) {
            if !device.online && device.wakeable && !model.wakeUnavailable {
                Button { Task { await model.wake(device.name) } } label: { Label(texts[.wakeDevice], systemImage: "power") }
                    .buttonStyle(ShapeButtonStyle())
            }
            if device.runsJobs {
                if device.extended(at: now) == nil {
                    Button { window.extending = device.name } label: { Label(texts[.extend], systemImage: "clock") }
                        .buttonStyle(ShapeButtonStyle())
                        .extendPopover(device)
                }
                if device.paused.isPaused {
                    Button { window.pause(device.name, .off, model, texts) } label: { Label(texts[.resumeDevice], systemImage: "play") }
                        .buttonStyle(ShapeButtonStyle(kind: .accent))
                } else {
                    Menu {
                        PauseChoices(device: device, now: now)
                    } label: {
                        Label(texts[.pauseDevice], systemImage: "pause")
                    }
                    .menuStyle(.button)
                    .buttonStyle(ShapeButtonStyle())
                    .menuIndicator(.hidden)
                    .fixedSize()
                }
            }
        }
    }
}

/// Until when the device computes whatever pauses it, with the ways to change or end that.
private struct ExceptionCard: View {
    let device: Device
    let note: String
    let now: Date
    @Environment(NetworkModel.self) private var model
    @Environment(WindowState.self) private var window
    @Environment(\.texts) private var texts

    var body: some View {
        Card(padding: EdgeInsets(top: 6, leading: 16, bottom: 6, trailing: 6)) {
            HStack(spacing: 8) {
                HStack(spacing: 10) {
                    StateMark(.special)
                    VStack(alignment: .leading, spacing: 1) {
                        Line(note, hover: note)
                        Wrapping(texts.extendEffect(device, now: now))
                    }
                    .padding(.vertical, 6)
                }
                Button(texts[.extendedChange]) { window.extending = device.name }
                    .buttonStyle(ShapeButtonStyle())
                    .extendPopover(device)
                Button(texts[.extendedEnd]) { window.extend(device.name, until: nil, model, texts) }
                    .buttonStyle(ShapeButtonStyle(kind: .quiet))
            }
        }
    }
}

private extension View {
    /// The question until when the device computes, at the button that asks it; a menu elsewhere can open it too.
    func extendPopover(_ device: Device) -> some View { modifier(ExtendPopover(device: device)) }
}

private struct ExtendPopover: ViewModifier {
    let device: Device
    @Environment(WindowState.self) private var window

    func body(content: Content) -> some View {
        let shown = Binding(get: { window.extending == device.name }, set: { if !$0 { window.extending = nil } })
        content.popover(isPresented: shown, arrowEdge: .bottom) {
            ExtendPanel(device: device) { window.extending = nil }
        }
    }
}

/// Curves below their names; under the pointer the values of that moment stand beside the names,
/// so that nothing covers the lines.
private struct CurveBlock: View {
    let title: String?
    let curves: DeviceCurves
    let lines: [Curve]
    let range: ClosedRange<Double>
    let marks: [Double]
    let unit: String
    @Environment(\.texts) private var texts
    @State private var hovered: Int?

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 14) {
                if let title { Line(title) }
                ForEach(lines) { line in
                    HStack(spacing: 6) {
                        Circle().fill(Palette.series(line.sensor)).frame(width: 7, height: 7)
                        Line(texts.curveName(line.sensor), size: 12, color: Palette.secondaryText)
                    }
                    .fixedSize()
                }
                Spacer(minLength: 0)
                if let hovered, let values = texts.curveTip(curves, lines, step: hovered) {
                    Line(values, size: 12)
                }
            }
            if lines.isEmpty {
                Line(texts[.deviceNoHistory], color: Palette.secondaryText)
            } else {
                CurvesChart(curves: curves, lines: lines, range: range, marks: marks, hovered: $hovered) { texts.sensorValue(unit, $0) }
            }
        }
    }
}

/// Values of a device over time as lines; gaps where nothing was measured stay empty.
private struct CurvesChart: View {
    let curves: DeviceCurves
    let lines: [Curve]
    let range: ClosedRange<Double>
    let marks: [Double]
    /// The step under the pointer.
    @Binding var hovered: Int?
    let label: (Double) -> String
    @Environment(\.texts) private var texts
    @Environment(\.fontScale) private var scale
    @State private var width: CGFloat = 0

    /// A line without a gap; one curve is drawn as several.
    private struct Run: Identifiable {
        let id: String
        let sensor: String
        var points: [(index: Int, value: Double)]
    }

    private var runs: [Run] {
        lines.flatMap { line in
            var runs: [Run] = []
            for (index, value) in line.points.enumerated() {
                guard let value else { continue }
                if let last = runs.last?.points.last, last.index == index - 1 {
                    runs[runs.count - 1].points.append((index, value))
                } else {
                    runs.append(Run(id: "\(line.sensor)-\(index)", sensor: line.sensor, points: [(index, value)]))
                }
            }
            return runs
        }
    }

    var body: some View {
        Chart {
            ForEach(runs) { run in
                ForEach(run.points, id: \.index) { point in
                    LineMark(x: .value("Time", curves.time(point.index)), y: .value("Value", min(max(point.value, range.lowerBound), range.upperBound)),
                             series: .value("Line", run.id))
                        .foregroundStyle(Palette.series(run.sensor))
                        .lineStyle(StrokeStyle(lineWidth: 1.6, lineCap: .round, lineJoin: .round))
                }
            }
            if let hovered {
                RuleMark(x: .value("Time", curves.time(hovered)))
                    .foregroundStyle(Palette.secondaryText.opacity(0.6))
                    .lineStyle(StrokeStyle(lineWidth: 1))
            }
        }
        .chartLegend(.hidden)
        .chartXScale(domain: curves.start...curves.end)
        .chartYScale(domain: range)
        .chartXAxis {
            AxisMarks(values: curves.ticks) { value in
                AxisValueLabel(anchor: anchor(value.as(Date.self))) {
                    if let date = value.as(Date.self) {
                        AxisText(texts.curveTick(curves.span, date), scale: scale)
                    }
                }
            }
        }
        .chartYAxis {
            AxisMarks(position: .leading, values: marks) { value in
                AxisGridLine(stroke: StrokeStyle(lineWidth: 1)).foregroundStyle(Palette.line)
                AxisValueLabel {
                    if let mark = value.as(Double.self) {
                        AxisText(label(mark), scale: scale)
                    }
                }
            }
        }
        .chartOverlay { proxy in
            GeometryReader { geometry in
                Rectangle().fill(.clear).contentShape(Rectangle())
                    .onContinuousHover { phase in
                        switch phase {
                        case .active(let point):
                            guard let frame = proxy.plotFrame.map({ geometry[$0] }), let time = proxy.value(atX: point.x - frame.minX, as: Date.self) else { return }
                            let index = Int((time.timeIntervalSince(curves.start) / curves.step).rounded())
                            hovered = (0..<curves.count).contains(index) ? index : nil
                        case .ended: hovered = nil
                        }
                    }
            }
        }
        .frame(height: ComputeBars.height + 20 * scale)
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
    }

    /// A time stands below the middle of its tick, or to its left where it would be cut off at the end.
    private func anchor(_ tick: Date?) -> UnitPoint {
        guard let tick else { return .top }
        let room = AxisText.width(texts.curveTick(curves.span, tick), scale: scale) / 2
        return AxisText.fits(tick, from: curves.start, to: curves.end, width: width, room: room) ? .top : .topTrailing
    }
}
