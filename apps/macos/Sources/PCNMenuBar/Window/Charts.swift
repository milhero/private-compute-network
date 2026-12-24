import Charts
import PCNKit
import SwiftUI

/// Compute time per hour, day, week or month. Under the pointer a bar tells which devices computed.
struct ComputeBars: View {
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
                Line(texts[.kpiNoJobs], color: Palette.secondaryText)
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
                BarMark(x: .value("Bucket", String(index)), y: .value("Time", bar.total),
                        width: .fixed(chart.bars.count > 24 ? 9 : 22))
                    .foregroundStyle(Palette.accent)
                    .cornerRadius(3)
                if hovered == index, !bar.devices.isEmpty {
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
                        AxisText(texts.barLabel(chart.bars[index].start, unit: unit), scale: scale,
                                 color: chart.bars[index].isCurrent ? Palette.text : Palette.secondaryText)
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
        .frame(height: Self.height + 20 * scale)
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
            + bar.devices.map { $0.device + " " + texts.length($0.time) }.joined(separator: Texts.separator)
    }
}

/// A word or time at an axis. A chart measures its labels without the environment around it, so
/// the text size comes along; else a larger text would be cut off.
struct AxisText: View {
    let text: String
    let scale: CGFloat
    let color: Color

    init(_ text: String, scale: CGFloat, color: Color = Palette.secondaryText) {
        self.text = text
        self.scale = scale
        self.color = color
    }

    var body: some View {
        Text(text).scaled(12).foregroundStyle(color).environment(\.fontScale, scale)
    }

    /// About how wide the text gets.
    static func width(_ text: String, scale: CGFloat) -> CGFloat { (CGFloat(text.count) * 6.5 + 6) * scale }

    /// Whether a time fits below an axis before its end. `room` is what it needs to the right of its tick.
    static func fits(_ time: Date, from start: Date, to end: Date, width: CGFloat, room: CGFloat) -> Bool {
        let span = end.timeIntervalSince(start)
        guard span > 0, width > 0 else { return true }
        return end.timeIntervalSince(time) / span * width >= room
    }
}

/// The small label that appears over a chart under the pointer.
struct Tip: View {
    let text: String

    var body: some View {
        Text(text)
            .scaled(12)
            .foregroundStyle(Palette.text)
            .lineLimit(3)
            .padding(.horizontal, 8)
            .padding(.vertical, 5)
            .background(Palette.card, in: RoundedRectangle(cornerRadius: 6, style: .continuous))
            .overlay(RoundedRectangle(cornerRadius: 6, style: .continuous).strokeBorder(Palette.line))
            .fixedSize()
    }
}

/// A day's jobs: one row per device, one bar per job, jobs at the same time above each other, and a
/// line for now. A click on a bar opens the job's log; under the pointer a bar tells the job and its times.
struct TimelineChart: View {
    let model: TimelineModel
    var open: ((Job) -> Void)?
    @Environment(\.texts) private var texts
    @Environment(\.fontScale) private var scale
    @State private var hovered: TimelineBar?
    @State private var width: CGFloat = 0

    private static let rowHeight: CGFloat = 28
    private static let laneGap: CGFloat = 2

    var body: some View {
        // The device names sit in their own column, row for row beside the plot, so a bar that
        // starts at the left edge never covers a name.
        HStack(alignment: .top, spacing: 12) {
            VStack(alignment: .leading, spacing: 0) {
                ForEach(model.rows) { row in
                    Line(row.device, size: 12, color: Palette.secondaryText, mono: true)
                        .frame(height: Self.rowHeight * scale)
                }
            }
            .frame(maxWidth: 160 * scale, alignment: .leading)
            .fixedSize(horizontal: true, vertical: false)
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
                    // What is over is gray, what runs or failed stands out.
                    let color = Palette.color(for: Mark(bar.job.state))
                    let radius: CGFloat = bar.lanes == 1 ? 3 : 2
                    BarMark(xStart: .value("Start", bar.start), xEnd: .value("End", visibleEnd(bar)),
                            y: .value("Device", row.device), height: .fixed(Self.height(bar)))
                        .foregroundStyle(color.opacity(bar.job.state == .cancelled ? 0.45 : 1))
                        .cornerRadius(radius)
                        .offset(y: Self.offset(bar))
                    if let expected = bar.expectedEnd, expected > visibleEnd(bar) {
                        // The rest of a running job's forecast: a faint fill.
                        BarMark(xStart: .value("Start", visibleEnd(bar)), xEnd: .value("End", expected),
                                y: .value("Device", row.device), height: .fixed(Self.height(bar)))
                            .foregroundStyle(color.opacity(0.3))
                            .cornerRadius(radius)
                            .offset(y: Self.offset(bar))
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
                if let date = value.as(Date.self), fits(date) {
                    AxisValueLabel { AxisText(texts.timeOfDay(date), scale: scale) }
                }
            }
        }
        .chartYAxis(.hidden)
        .chartPlotStyle { $0.frame(height: CGFloat(model.rows.count) * Self.rowHeight * scale) }
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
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

    /// The last tick of the day can be too close to the end for its time.
    private func fits(_ tick: Date) -> Bool {
        AxisText.fits(tick, from: model.start, to: model.end, width: width, room: AxisText.width(texts.timeOfDay(tick), scale: scale))
    }

    /// A job that ran alone has the full height; two or three share it.
    private static func height(_ bar: TimelineBar) -> CGFloat {
        switch bar.lanes {
        case 1: 14
        case 2: 7
        default: 6
        }
    }

    /// From the middle of the row to the middle of the bar's lane.
    private static func offset(_ bar: TimelineBar) -> CGFloat {
        (CGFloat(bar.lane) - CGFloat(bar.lanes - 1) / 2) * (height(bar) + laneGap)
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
        let near = row.bars.filter { $0.start.addingTimeInterval(-slack) <= time && time <= visibleEnd($0).addingTimeInterval(slack) }
        // Of jobs above each other the one whose lane the pointer is closest to.
        let middle = proxy.position(forY: device) ?? y
        return near.min { abs(Self.offset($0) - (y - middle)) < abs(Self.offset($1) - (y - middle)) }
    }

    private func tip(_ bar: TimelineBar) -> String {
        let end = bar.job.state.isActive ? "" : texts.timeOfDay(bar.end) + Texts.separator
        return Texts.jobName(bar.job) + "\n" + texts.timeOfDay(bar.start) + " – " + end + texts.stateName(bar.job.state)
    }
}
