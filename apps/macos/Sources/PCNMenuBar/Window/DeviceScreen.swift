import Charts
import PCNKit
import SwiftUI

/// One device: what it is doing, its load over time, what slows jobs on it, what jobs may use,
/// and its last jobs.
struct DeviceScreen: View {
    let name: String
    @Environment(NetworkModel.self) private var model
    @Environment(PageData.self) private var data
    @Environment(WindowState.self) private var window
    @Environment(\.texts) private var texts
    @Environment(\.accent) private var accent
    @State private var loaded: Loaded?
    @State private var problem: Problem?
    @State private var jobs: [Job]?
    @State private var width: CGFloat = 0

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
        @Bindable var window = window
        // The curves move on once a minute, and an offline device says since when.
        TimelineView(.periodic(from: .now, by: 60)) { context in
            PageFrame(title: name, dot: device.map { Palette.color(for: Sidebar.show($0), accent: accent) },
                      note: device.map { texts.deviceStatus($0, jobs: model.jobs, now: context.date) }) {
                HStack(spacing: 12) {
                    if let device { DeviceActions(device: device) }
                    Picker(texts[.deviceLoad], selection: $window.deviceSpan) {
                        ForEach(DeviceSpan.allCases, id: \.self) { Text(texts.spanName($0)).tag($0) }
                    }
                    .pickerStyle(.segmented)
                    .labelsHidden()
                    .fixedSize()
                }
            } content: {
                VStack(alignment: .leading, spacing: Ui.gap) {
                    if let device { page(device, now: context.date) }
                }
                .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
            }
            .task(id: LoadKey(span: window.deviceSpan, revision: data.revision, minute: context.date)) { await reload() }
        }
    }

    private struct LoadKey: Hashable {
        let span: DeviceSpan
        let revision: Int
        let minute: Date
    }

    private func reload() async {
        let span = window.deviceSpan
        async let recent = data.jobs(JobQuery(device: name, limit: 6))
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
        if device.online {
            FigureCards(figures: texts.deviceFigures(device).map { Figure(title: $0.title, value: $0.value, detail: $0.detail) }, width: width)
        }
        if let loaded {
            let curves = DevicePage.curves(loaded.measured, device: device, span: loaded.span, now: now, zone: data.zone)
            card(texts[.deviceLoad], curves, curves.load, range: 0...100, marks: [0, 50, 100], unit: "_percent")
            if !curves.heat.isEmpty {
                let top = max(80, ((curves.heat.flatMap(\.points).compactMap(\.self).max() ?? 0) / 20).rounded(.up) * 20)
                card(texts[.deviceTemperature], curves, curves.heat, range: 20...top,
                     marks: Array(stride(from: 20, through: top, by: 20)), unit: "_temp")
            }
        } else if let problem {
            Card {
                Line(texts[.deviceLoad], weight: .medium, color: Palette.secondaryText)
                switch problem {
                case .agentTooOld: Wrapping(texts[.deviceAgentTooOld])
                case .failed(let message): FailureLine(message: message) { data.invalidate() }
                }
            }
        }
        WeightedColumns(weights: [1, 1], spacing: Ui.gap) {
            Card(spacing: 10) {
                Line(texts[.deviceSlows], weight: .medium, color: Palette.secondaryText)
                if let loaded {
                    ForEach(texts.deviceSlows(device, loaded.measured), id: \.self) { Wrapping($0, color: Palette.text) }
                } else {
                    Line("–", size: 12.5, color: Palette.tertiaryText)
                }
            }
            Card(spacing: 10) {
                Line(texts[.deviceLimits], weight: .medium, color: Palette.secondaryText)
                ForEach(texts.deviceLimits(device), id: \.title) { row in
                    HStack(spacing: 12) {
                        Line(row.title, size: 12.5, color: Palette.secondaryText)
                        Spacer(minLength: 8)
                        Line(row.value, size: 12.5, hover: row.value)
                    }
                }
            }
        }
        if let jobs { recentJobs(jobs, now: now) }
    }

    @ViewBuilder private func card(_ title: String, _ curves: DeviceCurves, _ lines: [Curve], range: ClosedRange<Double>,
                                   marks: [Double], unit: String) -> some View {
        Card(spacing: 14) {
            HStack(spacing: 14) {
                Line(title, weight: .medium, color: Palette.secondaryText)
                Spacer(minLength: 12)
                ForEach(lines) { line in
                    HStack(spacing: 6) {
                        Dot(color: CurvesChart.color(line.sensor))
                        Line(texts.curveName(line.sensor), size: 12, color: Palette.secondaryText)
                    }
                    .fixedSize()
                }
            }
            if lines.isEmpty {
                Line(texts[.deviceNoHistory], size: 12.5, color: Palette.tertiaryText)
            } else {
                CurvesChart(curves: curves, lines: lines, range: range, marks: marks) { texts.sensorValue(unit, $0) }
            }
        }
    }

    private func recentJobs(_ jobs: [Job], now: Date) -> some View {
        Card(spacing: 2) {
            HStack {
                Line(texts[.deviceRecentJobs], weight: .medium, color: Palette.secondaryText)
                Spacer(minLength: 12)
                Button(texts[.deviceAllJobs]) { window.showHistory(HistoryFilter(device: name, range: .week)) }
                    .buttonStyle(ShapeButtonStyle(kind: .quiet))
                    // Its words, not its empty surface, end where the rows end.
                    .padding(.trailing, -12)
            }
            .padding(.bottom, 4)
            if jobs.isEmpty { Line(texts[.kpiNoJobs], size: 12.5, color: Palette.tertiaryText) }
            ForEach(HistoryPage.rows(jobs, now: now)) { row in
                JobRow(job: row.job, dot: Palette.color(for: row.job.state, accent: accent), detail: row.job.spec.project,
                       trailing: [row.duration.map(texts.length), row.job.finished.map { texts.finishedAt($0, now: now) } ?? texts.stateName(row.job.state)]
                           .compactMap(\.self).joined(separator: Texts.separator))
                    .help(texts.stateName(row.job.state))
            }
        }
    }
}

/// Pause, resume or wake a device, as buttons on its page.
private struct DeviceActions: View {
    let device: Device
    @Environment(NetworkModel.self) private var model
    @Environment(WindowState.self) private var window
    @Environment(\.texts) private var texts

    var body: some View {
        if !device.online && device.wakeable && !model.wakeUnavailable {
            Button { Task { await model.wake(device.name) } } label: { Label(texts[.wakeDevice], systemImage: "power") }
                .buttonStyle(ShapeButtonStyle())
        }
        if device.paused.isPaused {
            Button { window.pause(device.name, .off, model, texts) } label: { Label(texts[.resumeDevice], systemImage: "play") }
                .buttonStyle(ShapeButtonStyle())
        } else if device.lastSeen != nil || device.online {
            Menu {
                Button(texts[.pauseNow]) { window.pause(device.name, .now, model, texts) }
                Button(texts[.pauseAfterJob]) { window.pause(device.name, .afterJob, model, texts) }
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

/// Values of a device over time as lines; gaps where nothing was measured stay empty. Under the
/// pointer it tells the values of that moment.
struct CurvesChart: View {
    let curves: DeviceCurves
    let lines: [Curve]
    let range: ClosedRange<Double>
    let marks: [Double]
    let label: (Double) -> String
    @Environment(\.texts) private var texts
    @State private var hovered: Int?

    /// The same colour for a part of the machine in every chart: processor, graphics, memory.
    static func color(_ sensor: String) -> Color {
        Palette.device(sensor == DevicePage.memory ? "teal" : sensor.hasPrefix("gpu") ? "purple" : "blue", device: "")
    }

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
                        .foregroundStyle(Self.color(run.sensor))
                        .lineStyle(StrokeStyle(lineWidth: 1.6, lineCap: .round, lineJoin: .round))
                }
            }
            if let hovered, let tip = texts.curveTip(curves, lines, step: hovered) {
                RuleMark(x: .value("Time", curves.time(hovered)))
                    .foregroundStyle(Palette.secondaryText.opacity(0.6))
                    .lineStyle(StrokeStyle(lineWidth: 1))
                    .annotation(position: .top, spacing: 2, overflowResolution: .init(x: .fit(to: .chart), y: .disabled)) { Tip(text: tip) }
            }
        }
        .chartLegend(.hidden)
        .chartXScale(domain: curves.start...curves.end)
        .chartYScale(domain: range)
        .chartXAxis {
            AxisMarks(values: curves.ticks) { value in
                AxisValueLabel(anchor: .top) {
                    if let date = value.as(Date.self) {
                        Text(texts.curveTick(curves.span, date)).scaled(11).foregroundStyle(Palette.tertiaryText)
                    }
                }
            }
        }
        .chartYAxis {
            AxisMarks(position: .leading, values: marks) { value in
                AxisGridLine(stroke: StrokeStyle(lineWidth: 1)).foregroundStyle(Palette.line)
                AxisValueLabel {
                    if let mark = value.as(Double.self) {
                        Text(label(mark)).scaled(11).foregroundStyle(Palette.tertiaryText)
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
        .frame(height: StackedBars.height + 20)
    }
}
