import Charts
import PCNKit
import SwiftUI

/// Compute time per bucket, one stacked segment per device in its colour. Under the pointer a
/// bar tells its time per device.
struct StackedBars: View {
    let chart: ComputeChart
    let unit: BarUnit
    @Environment(\.texts) private var texts
    @Environment(\.fontScale) private var scale
    @State private var hovered: Int?

    static let height: CGFloat = 132

    var body: some View {
        if chart.bars.isEmpty || chart.max <= 0 {
            VStack(spacing: 0) {
                Spacer()
                Line(texts[.kpiNoJobs], size: 12.5, color: Palette.tertiaryText)
                Spacer()
                Hairline()
            }
            .frame(height: Self.height)
        } else {
            bars
        }
    }

    private var bars: some View {
        Chart {
            ForEach(Array(chart.bars.enumerated()), id: \.offset) { index, bar in
                ForEach(bar.segments, id: \.device) { segment in
                    BarMark(x: .value("Bucket", String(index)), y: .value("Time", segment.time),
                            width: .fixed(chart.bars.count > 24 ? 9 : 22))
                        .foregroundStyle(Palette.device(segment.color, device: segment.device))
                        .cornerRadius(2)
                }
                if hovered == index, !bar.segments.isEmpty {
                    RuleMark(x: .value("Bucket", String(index)))
                        .foregroundStyle(.clear)
                        .annotation(position: .top, spacing: 0, overflowResolution: .init(x: .fit(to: .chart), y: .disabled)) {
                            Tip(text: tip(bar))
                        }
                }
            }
        }
        .chartYAxis(.hidden)
        .chartYScale(domain: 0...chart.max)
        // Every bucket of the period has its place, also the ones without a bar.
        .chartXScale(domain: chart.bars.indices.map(String.init))
        .chartXAxis {
            AxisMarks(values: chart.bars.indices.map(String.init)) { value in
                if let index = value.as(String.self).flatMap(Int.init), showsLabel(index) {
                    AxisValueLabel(centered: true) {
                        Text(texts.barLabel(chart.bars[index].start, unit: unit))
                            .scaled(11.5)
                            .foregroundStyle(chart.bars[index].isCurrent ? Palette.text : Palette.tertiaryText)
                    }
                }
            }
        }
        .chartOverlay { proxy in
            Rectangle().fill(.clear).contentShape(Rectangle())
                .onContinuousHover { phase in
                    switch phase {
                    case .active(let point): hovered = proxy.value(atX: point.x, as: String.self).flatMap(Int.init)
                    case .ended: hovered = nil
                    }
                }
        }
        // As tall as its card: the card beside it sets the height of the row.
        .frame(minHeight: Self.height + 20 * scale, idealHeight: Self.height + 20 * scale, maxHeight: .infinity)
    }

    /// Many bars leave no room to label each: the 1st and every 5th day; a day every third hour.
    private func showsLabel(_ index: Int) -> Bool {
        switch unit {
        case .hour: return index % 3 == 0
        case .weekday: return true
        case .day:
            let day = Int(texts.barLabel(chart.bars[index].start, unit: unit)) ?? 1
            return chart.bars.count <= 10 || day == 1 || day % 5 == 0
        case .week, .month: return index % ((chart.bars.count - 1) / 12 + 1) == 0
        }
    }

    private func tip(_ bar: ChartBar) -> String {
        texts.barSpan(bar.start, unit: unit) + ": "
            + bar.segments.map { $0.device + " " + texts.length($0.time) }.joined(separator: Texts.separator)
    }

    /// The devices in the chart, as coloured dots with names.
    static func legend(_ chart: ComputeChart) -> some View {
        var seen = Set<String>()
        let devices = chart.bars.flatMap(\.segments).filter { seen.insert($0.device).inserted }
        return HStack(spacing: 14) {
            ForEach(devices, id: \.device) { device in
                HStack(spacing: 6) {
                    Dot(color: Palette.device(device.color, device: device.device))
                    Line(device.device, size: 12, color: Palette.secondaryText, mono: true)
                        .frame(maxWidth: 140, alignment: .leading)
                        .fixedSize(horizontal: true, vertical: false)
                }
            }
        }
    }
}

/// The small label that appears over a chart under the pointer.
struct Tip: View {
    let text: String

    var body: some View {
        Text(text)
            .scaled(11.5)
            .foregroundStyle(Palette.text)
            .lineLimit(3)
            .padding(.horizontal, 8)
            .padding(.vertical, 5)
            .background(Palette.card, in: RoundedRectangle(cornerRadius: 6, style: .continuous))
            .overlay(RoundedRectangle(cornerRadius: 6, style: .continuous).strokeBorder(Palette.line))
            .fixedSize()
    }
}

/// A device's load over the last hour; gaps where no heartbeat came stay empty.
struct Sparkline: View {
    let points: [Double?]
    let color: Color
    var width: CGFloat = 56
    var height: CGFloat = 16

    var body: some View {
        Canvas { context, size in
            context.stroke(Self.path(points, in: size), with: .color(color),
                           style: StrokeStyle(lineWidth: 1.5, lineCap: .round, lineJoin: .round))
        }
        .frame(width: width, height: height)
        .accessibilityHidden(true)
    }

    static func path(_ points: [Double?], in size: CGSize) -> Path {
        var path = Path()
        guard points.count > 1 else { return path }
        let step = size.width / CGFloat(points.count - 1)
        var runStart: CGPoint?
        var runLength = 0
        func endRun() {
            // A single reading has no line to draw; it shows as a short dash.
            if runLength == 1, let start = runStart { path.addLine(to: CGPoint(x: start.x + 1.5, y: start.y)) }
            runStart = nil
            runLength = 0
        }
        for (index, value) in points.enumerated() {
            guard let value else {
                endRun()
                continue
            }
            let point = CGPoint(x: CGFloat(index) * step, y: 1 + (size.height - 2) * (1 - min(max(value, 0), 100) / 100))
            if runStart == nil {
                path.move(to: point)
                runStart = point
            } else {
                path.addLine(to: point)
            }
            runLength += 1
        }
        endRun()
        return path
    }
}

/// A day's jobs: one row per device, one bar per job, and a line for now. A click on a bar
/// opens the job's log; under the pointer a bar tells the job and its times.
struct TimelineChart: View {
    let model: TimelineModel
    var open: ((Job) -> Void)?
    @Environment(\.texts) private var texts
    @Environment(\.fontScale) private var scale
    @State private var hovered: TimelineBar?

    private static let rowHeight: CGFloat = 28
    private static let barHeight: CGFloat = 14

    var body: some View {
        // The device names sit in their own column, row for row beside the plot, so a bar that
        // starts at the left edge never covers a name.
        HStack(alignment: .top, spacing: 10) {
            VStack(alignment: .leading, spacing: 0) {
                ForEach(model.rows) { row in
                    Line(row.device, size: 12, color: Palette.secondaryText, mono: true)
                        .frame(height: Self.rowHeight * scale)
                }
            }
            .frame(width: Ui.nameColumn * scale, alignment: .leading)
            chart
        }
    }

    private var chart: some View {
        Chart {
            ForEach(model.rows) { row in
                // The lane of the device, through the middle of its row.
                RuleMark(y: .value("Device", row.device))
                    .foregroundStyle(Palette.line)
                    .lineStyle(StrokeStyle(lineWidth: 1))
                ForEach(row.bars) { bar in
                    let color = bar.job.state.isFailure ? Palette.failure : Palette.device(row.color, device: row.device)
                    BarMark(xStart: .value("Start", bar.start), xEnd: .value("End", visibleEnd(bar)),
                            y: .value("Device", row.device), height: .fixed(Self.barHeight))
                        .foregroundStyle(color)
                        .cornerRadius(3)
                    if let expected = bar.expectedEnd, expected > visibleEnd(bar) {
                        // The rest of a running job's forecast: a faint fill.
                        BarMark(xStart: .value("Start", visibleEnd(bar)), xEnd: .value("End", expected),
                                y: .value("Device", row.device), height: .fixed(Self.barHeight))
                            .foregroundStyle(color.opacity(0.3))
                            .cornerRadius(3)
                    }
                }
            }
            if let now = model.now {
                RuleMark(x: .value("Now", now))
                    .foregroundStyle(Palette.secondaryText)
                    .lineStyle(StrokeStyle(lineWidth: 1.5))
            }
            if let bar = hovered, let row = model.rows.first(where: { $0.bars.contains(bar) }) {
                PointMark(x: .value("Start", bar.start), y: .value("Device", row.device))
                    .opacity(0)
                    .annotation(position: .top, spacing: 4, overflowResolution: .init(x: .fit(to: .chart), y: .fit(to: .chart))) {
                        Tip(text: tip(bar))
                    }
            }
        }
        .chartXScale(domain: model.start...model.end)
        .chartYScale(domain: model.rows.map(\.device))
        .chartXAxis {
            AxisMarks(values: model.ticks) { value in
                AxisTick(length: 3, stroke: StrokeStyle(lineWidth: 1)).foregroundStyle(Palette.line)
                AxisValueLabel {
                    if let date = value.as(Date.self) {
                        Text(texts.timeOfDay(date)).scaled(11).foregroundStyle(Palette.tertiaryText)
                    }
                }
            }
        }
        .chartYAxis(.hidden)
        .chartPlotStyle { $0.frame(height: CGFloat(model.rows.count) * Self.rowHeight * scale) }
        .chartOverlay { proxy in
            GeometryReader { geometry in
                Rectangle().fill(.clear).contentShape(Rectangle())
                    .onContinuousHover { phase in
                        switch phase {
                        case .active(let point): hovered = bar(at: point, proxy: proxy, geometry: geometry)
                        case .ended: hovered = nil
                        }
                    }
                    .onTapGesture { point in
                        if let bar = bar(at: point, proxy: proxy, geometry: geometry) { open?(bar.job) }
                    }
                    .pointerStyle(hovered == nil || open == nil ? .default : .link)
            }
        }
    }

    /// A very short job still gets a bar that can be seen and clicked.
    private func visibleEnd(_ bar: TimelineBar) -> Date {
        let shortest = (model.end.timeIntervalSince(model.start)) / 300
        return max(bar.end, bar.start.addingTimeInterval(shortest))
    }

    private func bar(at point: CGPoint, proxy: ChartProxy, geometry: GeometryProxy) -> TimelineBar? {
        guard let frame = proxy.plotFrame.map({ geometry[$0] }) else { return nil }
        let x = point.x - frame.minX
        let y = point.y - frame.minY
        guard let device = proxy.value(atY: y, as: String.self),
              let row = model.rows.first(where: { $0.device == device }),
              let time = proxy.value(atX: x, as: Date.self) else { return nil }
        // A little slack on both sides, so a thin bar is easy to hit.
        let slack = model.end.timeIntervalSince(model.start) / 400
        return row.bars.last { $0.start.addingTimeInterval(-slack) <= time && time <= visibleEnd($0).addingTimeInterval(slack) }
    }

    private func tip(_ bar: TimelineBar) -> String {
        let end = bar.job.state.isActive ? texts.stateName(bar.job.state) : texts.timeOfDay(bar.end)
        return Texts.jobName(bar.job) + "\n" + texts.timeOfDay(bar.start) + " – " + end + Texts.separator + texts.stateName(bar.job.state)
    }
}
