import Observation
import ServiceManagement

/// "Open at login" through `SMAppService.mainApp`. It only works for an app
/// bundle, so it is unavailable when the binary runs straight from `swift run`.
@MainActor
@Observable
final class LoginItem {
    private(set) var status: SMAppService.Status = .notRegistered
    let isAvailable = AppLaunch.isBundledApp

    var isEnabled: Bool { status == .enabled || status == .requiresApproval }
    var needsApproval: Bool { status == .requiresApproval }

    init() { refresh() }

    func refresh() {
        guard isAvailable else { return }
        status = SMAppService.mainApp.status
    }

    func set(_ enabled: Bool) {
        guard isAvailable else { return }
        do {
            if enabled {
                try SMAppService.mainApp.register()
            } else {
                try SMAppService.mainApp.unregister()
            }
        } catch {
            // The switch simply shows the real state again; macOS explains approvals itself.
        }
        refresh()
        if needsApproval { SMAppService.openSystemSettingsLoginItems() }
    }
}
