import AppKit
import PCNKit

/// The hub and the agent on this Mac, as far as they come from this app.
@MainActor
enum Services {
    private static let versionKey = "servicesVersion"

    /// Opens Terminal with `pcn setup`.
    static func setUp() {
        guard let file = try? Setup().write(), NSWorkspace.shared.open(file) else {
            NSSound.beep()
            return
        }
    }

    /// After an update of the app its services still run the old programs. launchd starts them again
    /// when they end.
    static func restartAfterUpdate() {
        guard AppLaunch.isBundledApp, !AppLaunch.isMock else { return }
        let info = Bundle.main.infoDictionary
        let version = ["CFBundleShortVersionString", "CFBundleVersion"].compactMap { info?[$0] as? String }.joined(separator: " ")
        guard UserDefaults.standard.string(forKey: versionKey) != version else { return }
        for service in Setup().ownServices {
            let launchctl = Process()
            launchctl.executableURL = URL(filePath: "/bin/launchctl")
            launchctl.arguments = ["kill", "SIGTERM", "gui/\(getuid())/\(service)"]
            do { try launchctl.run() } catch { return }
        }
        UserDefaults.standard.set(version, forKey: versionKey)
    }
}
