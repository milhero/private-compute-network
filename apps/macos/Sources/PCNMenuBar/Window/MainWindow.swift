import PCNKit
import SwiftUI

/// What the window shows: the open page, a job's log beside it, and a question or a problem
/// in front of it.
@MainActor
@Observable
final class WindowState {
    private(set) var page: PageKind = .overview
    /// The device whose page is open.
    private(set) var device = ""
    /// How far back the curves of a device go; the same for all of them.
    var deviceSpan = DeviceSpan.day
    /// The job whose log shows on the right; leaving the page closes it.
    var log: Job?
    /// The job whose cancelling waits for a yes.
    var cancelling: Job?
    /// The history's filters; they stay while other pages are open.
    var historyFilter = HistoryFilter.standard
    /// Something that went wrong, said in a dialog.
    var problem: String?

    func go(_ page: PageKind) {
        guard page != self.page else { return }
        self.page = page
        log = nil
    }

    /// Opens a job's log from anywhere: a running or waiting job beside the jobs, a finished
    /// one beside the history.
    func showLog(_ job: Job) {
        go(job.state.isActive || job.state == .queued ? .jobs : .history)
        log = job
    }

    /// Opens the history on the runs a filter names, such as those of one device.
    func showHistory(_ filter: HistoryFilter) {
        historyFilter = filter
        go(.history)
    }

    func showDevice(_ name: String) {
        device = name
        go(.device)
    }

    /// Pauses or resumes a device; a refusal is said in a dialog.
    func pause(_ device: String, _ mode: PauseMode, _ model: NetworkModel, _ texts: Texts) {
        Task {
            do {
                try await model.pause(device: device, mode: mode)
            } catch {
                problem = texts.loadProblem(error)
            }
        }
    }

    /// Opens a job's log beside the page that shows it.
    func openLog(_ job: Job) {
        log = job
    }
}

/// The app's window: the sidebar with the pages and devices, the open page, and the log of a
/// job on the right while it is open.
struct MainWindow: View {
    @State private var window = WindowState()
    @Environment(NetworkModel.self) private var model
    @Environment(PageData.self) private var data
    @Environment(SettingsStore.self) private var store
    @Environment(\.openSettings) private var openSettings
    @Environment(\.texts) private var texts

    var body: some View {
        HStack(spacing: 0) {
            SidebarView()
            page
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            if let job = window.log {
                LogPane(job: job)
                    .id(job.id)
            }
        }
        .background(Palette.background)
        .background {
            // No button on screen: ⌘R asks the hub again, like in a browser.
            Button("") { data.invalidate() }
                .keyboardShortcut("r")
                .opacity(0)
                .accessibilityHidden(true)
        }
        .ignoresSafeArea()
        .task {
            await openStartPage()
            if AppLaunch.settingsTab != nil { openSettings() }
        }
        .environment(window)
        .environment(\.fontScale, store.settings.fontSize.scale)
        .alert(window.problem ?? "", isPresented: problemShown) {
            Button(texts[.logClose]) {}
        }
        .confirmationDialog(cancelTitle, isPresented: cancelAsked, titleVisibility: .visible) {
            Button(texts[.cancelJobConfirm], role: .destructive) { confirmCancel() }
            Button(texts[.cancelJobKeep], role: .cancel) {}
        } message: {
            if let device = window.cancelling?.device {
                Text(texts.format(.cancelJobBody, device))
            }
        }
    }

    @ViewBuilder private var page: some View {
        switch window.page {
        case .overview: OverviewScreen()
        case .jobs: JobsScreen()
        case .history: HistoryScreen()
        case .projects: ProjectsScreen()
        case .statistics: StatisticsScreen()
        case .device: DeviceScreen(name: window.device).id(window.device)
        }
    }

    private var problemShown: Binding<Bool> {
        Binding(get: { window.problem != nil }, set: { if !$0 { window.problem = nil } })
    }

    private var cancelAsked: Binding<Bool> {
        Binding(get: { window.cancelling != nil }, set: { if !$0 { window.cancelling = nil } })
    }

    private var cancelTitle: String {
        window.cancelling.map { texts.format(.cancelJobTitle, Texts.jobTitle($0)) } ?? ""
    }

    private func openStartPage() async {
        guard let start = AppLaunch.startPage else { return }
        if start.page == .device {
            // The first device the network tells of.
            for _ in 0..<100 where model.devices.isEmpty { try? await Task.sleep(for: .milliseconds(100)) }
            if let first = Sidebar.build(devices: model.devices, jobs: [], thisDevice: nil, load: .empty, now: .now).devices.first {
                window.showDevice(first.device.name)
            }
            return
        }
        window.go(start.page)
        guard start.log else { return }
        let wanted: (Job) -> Bool = start.page == .jobs ? { $0.state.isActive } : { $0.state.isTerminal }
        for _ in 0..<100 {
            if let job = model.jobs.first(where: wanted) {
                window.openLog(job)
                return
            }
            try? await Task.sleep(for: .milliseconds(100))
        }
    }

    private func confirmCancel() {
        guard let job = window.cancelling else { return }
        window.cancelling = nil
        Task {
            do {
                try await model.cancel(job: job.id)
                data.invalidate()
            } catch {
                window.problem = texts.format(.cancelJobFailed, texts.loadProblem(error))
            }
        }
    }
}
