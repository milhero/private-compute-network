import PCNKit
import SwiftUI

/// Where a waiting job runs: left to the hub, or on a device a person picks. Each device says when
/// it would be done, and the button says what will happen.
struct AssignPanel: View {
    let job: Job
    let close: () -> Void
    @Environment(NetworkModel.self) private var model
    @Environment(\.texts) private var texts
    @Environment(\.fontScale) private var scale
    /// The chosen device; nil leaves it to the hub.
    @State private var device: String?
    @State private var first: Bool
    @State private var force: Bool
    @State private var asking = false
    @State private var refused: String?

    init(job: Job, close: @escaping () -> Void) {
        self.job = job
        self.close = close
        _device = State(initialValue: job.placement?.device)
        _first = State(initialValue: job.placement?.first == true)
        _force = State(initialValue: job.placement?.force == true)
    }

    var body: some View {
        // The devices go on while the panel is open, so what it says of them is read again.
        TimelineView(.periodic(from: .now, by: 5)) { context in
            content(model.job(id: job.id) ?? job, now: context.date)
        }
        .padding(16)
        .frame(width: 360 * scale)
        .onChange(of: device) { refused = nil }
        .onChange(of: force) { refused = nil }
    }

    private func content(_ job: Job, now: Date) -> some View {
        let assign = Assignment.build(job, model.state)
        let option = assign.options.first { $0.device == device }
        let forces = force && option?.canForce == true
        return VStack(alignment: .leading, spacing: 2) {
            Line(texts.format(.assignTitle, Texts.jobTitle(job)), weight: .semibold)
                .padding(.bottom, 8)
            choice(nil, texts[.assignAutomatic], detail: texts.automaticDetail(assign), chosen: option == nil)
            ForEach(assign.options) { each in
                choice(each.device, each.device, detail: texts.assignDetail(each, model.state, now: now), chosen: each == option)
                    .disabled(each.kind == .impossible)
                    .opacity(each.kind == .impossible ? 0.55 : 1)
            }
            Hairline().padding(EdgeInsets(top: 10, leading: 0, bottom: 6, trailing: 0))
            Toggle(isOn: $first) { Line(texts[.assignFirst]) }
            if option?.canForce == true {
                Toggle(isOn: $force) { Line(texts[.assignForce]) }
            }
            if let hint = texts.assignHint(option, best: assign.best, force: forces, model.state, now: now) {
                Wrapping(hint).padding(.top, 6)
            }
            if let forecast = texts.assignForecast(job, option == nil ? assign.best : option?.estimate) {
                Wrapping(forecast).padding(.top, 6)
            }
            if let refused {
                Wrapping(refused, color: Palette.failure).padding(.top, 6)
            }
            HStack(spacing: 4) {
                Spacer(minLength: 0)
                Button(texts[.close]) { close() }
                    .buttonStyle(ShapeButtonStyle(kind: .quiet))
                    .keyboardShortcut(.cancelAction)
                Button(texts.assignButton(option, force: forces)) {
                    place(Placement(device: option?.device, force: forces, first: first))
                }
                .buttonStyle(ShapeButtonStyle(kind: .accent))
                .keyboardShortcut(.defaultAction)
                .disabled(asking)
            }
            .padding(.top, 14)
        }
        .toggleStyle(.checkbox)
    }

    /// One of the choices. Not a radio group of the system: that one cannot turn off a single choice
    /// and still say why.
    private func choice(_ device: String?, _ name: String, detail: String, chosen: Bool) -> some View {
        Button { self.device = device } label: {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Image(systemName: chosen ? "largecircle.fill.circle" : "circle")
                    .scaled(13)
                    .foregroundStyle(chosen ? Palette.accent : Palette.secondaryText)
                    .accessibilityHidden(true)
                VStack(alignment: .leading, spacing: 1) {
                    Line(name, mono: device != nil)
                    Wrapping(detail)
                }
            }
        }
        .buttonStyle(RowStyle())
        .padding(.horizontal, -6)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(chosen ? .isSelected : [])
    }

    private func place(_ placement: Placement) {
        asking = true
        Task {
            do {
                try await model.place(job: job.id, placement)
                close()
            } catch {
                refused = texts.format(.assignRefused, texts.loadProblem(error))
                await model.refresh()
            }
            asking = false
        }
    }
}
