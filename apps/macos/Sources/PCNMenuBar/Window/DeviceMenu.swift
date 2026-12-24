import PCNKit
import SwiftUI

/// What the app offers to do with a device: wake a sleeping one, pause or resume it, and let it
/// compute on until a time.
struct DeviceMenu: View {
    let device: Device
    let now: Date
    @Environment(NetworkModel.self) private var model
    @Environment(PageData.self) private var data
    @Environment(WindowState.self) private var window
    @Environment(\.texts) private var texts

    var body: some View {
        if !device.online && device.wakeable && !model.wakeUnavailable {
            Button(texts[.wakeDevice], systemImage: "power") {
                Task { await model.wake(device.name) }
            }
            if device.runsJobs { Divider() }
        }
        if device.runsJobs {
            if device.paused.isPaused {
                Button(texts[.resumeDevice], systemImage: "play") { window.pause(device.name, .off, model, texts) }
            } else {
                Menu(texts[.pauseDevice], systemImage: "pause") { PauseChoices(device: device, now: now) }
            }
            Menu(texts[.extend], systemImage: "clock") {
                ForEach(ExtensionTimes.suggested(now: now, zone: data.zone), id: \.self) { time in
                    Button(texts.extensionTimeName(time)) { window.extend(device.name, until: time.until, model, texts) }
                }
                Button(texts[.extendOther]) { window.askExtend(device.name) }
            }
            if device.extended(at: now) != nil {
                Button(texts[.extendedEndNow]) { window.extend(device.name, until: nil, model, texts) }
            }
        }
    }
}

/// Now, or once the running job is done. Pausing now also ends an exception, and says so.
struct PauseChoices: View {
    let device: Device
    let now: Date
    @Environment(NetworkModel.self) private var model
    @Environment(WindowState.self) private var window
    @Environment(\.texts) private var texts

    var body: some View {
        Button { window.pause(device.name, .now, model, texts) } label: {
            Text(texts[.pauseNow])
            if let extended = device.extended(at: now) {
                // A second text is the item's subtitle.
                Text(texts.format(.pauseEndsExtension, texts.timeOfDay(extended.until)))
            }
        }
        Button(texts[.pauseAfterJob]) { window.pause(device.name, .afterJob, model, texts) }
    }
}
