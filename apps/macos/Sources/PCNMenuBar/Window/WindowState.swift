import Foundation
import Observation
import PCNKit

/// What the window shows: the open page, a job's log beside it, and a question or a problem
/// in front of it. The menu bar view shares it, to open the window on a device's page.
@MainActor
@Observable
final class WindowState {
    static let shared = WindowState()

    private(set) var page: PageKind = .now
    /// The device whose page is open.
    private(set) var device = ""
    /// How far back the curves of a device go; the same for all of them.
    var deviceSpan = DeviceSpan.day
    /// The device whose page asks until when it keeps computing.
    var extending: String?
    /// The job whose log shows on the right; leaving the page closes it.
    var log: Job?
    /// The job whose cancelling waits for a yes.
    var cancelling: Job?
    /// The history's filters; they stay while other pages are open.
    var historyFilter = HistoryFilter.standard
    /// The jobs whose details are open above their log, and the projects open in the statistics;
    /// they stay open when the page shows again.
    var openDetails: Set<String> = []
    var openProjects: Set<String> = []
    /// Something that went wrong, said in a dialog.
    var problem: String?

    func go(_ page: PageKind) {
        guard page != self.page else { return }
        self.page = page
        log = nil
        extending = nil
    }

    /// Opens a job's log from anywhere: a running or waiting job beside the page Now, a finished
    /// one beside the history.
    func showLog(_ job: Job) {
        go(job.state.isActive || job.state == .queued ? .now : .history)
        log = job
    }

    /// Opens the history on the runs a filter names, such as those of one device.
    func showHistory(_ filter: HistoryFilter) {
        historyFilter = filter
        go(.history)
    }

    func showDevice(_ name: String) {
        if name != device { extending = nil }
        device = name
        go(.device)
    }

    /// Opens a device's page with the question until when it keeps computing.
    func askExtend(_ device: String) {
        showDevice(device)
        Task {
            // The question opens from a button of the page, so that has to be on screen first.
            try? await Task.sleep(for: .milliseconds(150))
            if page == .device && self.device == device { extending = device }
        }
    }

    /// Pauses or resumes a device; a refusal is said in a dialog.
    func pause(_ device: String, _ mode: PauseMode, _ model: NetworkModel, _ texts: Texts) {
        Task {
            do {
                try await model.pause(device: device, mode: mode)
            } catch {
                problem = texts.format(mode.isPaused ? .pauseDeviceFailed : .resumeDeviceFailed, device, texts.loadProblem(error))
            }
        }
    }

    /// Lets a device compute until a time, or ends that with nil; a refusal is said in a dialog.
    func extend(_ device: String, until: Date?, _ model: NetworkModel, _ texts: Texts) {
        Task {
            do {
                try await model.extend(device: device, until: until)
            } catch {
                problem = texts.format(.extendFailed, texts.loadProblem(error))
            }
        }
    }

    /// Opens a job's log beside the page that shows it.
    func openLog(_ job: Job) {
        log = job
    }
}
