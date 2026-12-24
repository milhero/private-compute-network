import PCNKit
import SwiftUI

/// Until when a device keeps computing, whatever would pause it, and what comes after.
struct ExtendPanel: View {
    let device: Device
    let close: () -> Void
    @Environment(NetworkModel.self) private var model
    @Environment(PageData.self) private var data
    @Environment(\.texts) private var texts
    @Environment(\.fontScale) private var scale
    /// The times offered when the panel opened, and the one chosen; nil is another time of day.
    @State private var offered: [ExtensionTime] = []
    @State private var chosen: ExtensionTime?
    @State private var clock = Date.now
    @State private var asking = false
    @State private var refused: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Line(texts.format(.extendTitle, device.name), weight: .semibold)
            Picker(texts[.extendUntil], selection: $chosen) {
                ForEach(offered, id: \.self) { Text(texts.extensionTimeName($0)).tag(ExtensionTime?.some($0)) }
                Text(texts[.extendOther]).tag(ExtensionTime?.none)
            }
            .pickerStyle(.segmented)
            .labelsHidden()
            if chosen == nil {
                DatePicker(texts[.extendUntil], selection: $clock, displayedComponents: .hourAndMinute)
                    .environment(\.locale, texts.locale)
                    .environment(\.timeZone, data.zone)
                    .fixedSize()
            }
            Wrapping(texts.extendEffect(device, now: .now))
            if let refused { Wrapping(refused, color: Palette.failure) }
            HStack(spacing: 4) {
                Spacer(minLength: 0)
                Button(texts[.close]) { close() }
                    .buttonStyle(ShapeButtonStyle(kind: .quiet))
                    .keyboardShortcut(.cancelAction)
                Button(texts.format(.extendConfirm, texts.timeOfDay(until)), action: extend)
                    .buttonStyle(ShapeButtonStyle(kind: .accent))
                    .keyboardShortcut(.defaultAction)
                    .disabled(asking)
            }
        }
        .padding(16)
        // The times fit in one line, also in English.
        .frame(width: 390 * scale)
        .onAppear(perform: start)
        .onChange(of: chosen) { refused = nil }
        .onChange(of: clock) { refused = nil }
    }

    /// To change an exception, begin with the one there is.
    private func start() {
        let now = Date.now
        offered = ExtensionTimes.suggested(now: now, zone: data.zone)
        let current = device.extended(at: now)?.until
        chosen = current.map { until in offered.first { $0.until == until } } ?? offered.first
        clock = current ?? ExtensionTimes.next(hour: 2, now: now, zone: data.zone)
    }

    private var until: Date {
        if let chosen { return chosen.until }
        let time = Calendar.days(in: data.zone).dateComponents([.hour, .minute], from: clock)
        return ExtensionTimes.next(hour: time.hour ?? 0, minute: time.minute ?? 0, now: .now, zone: data.zone)
    }

    private func extend() {
        asking = true
        Task {
            do {
                try await model.extend(device: device.name, until: until)
                close()
            } catch {
                refused = texts.format(.extendFailed, texts.loadProblem(error))
            }
            asking = false
        }
    }
}
