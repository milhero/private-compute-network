import Foundation
import Observation
import PCNKit
import UserNotifications

/// Posts a notification when a job finishes or fails, if the user wants that.
/// Notifications need an app bundle, so this does nothing under `swift run`.
@MainActor
@Observable
final class JobNotifier: NSObject {
    let isAvailable = AppLaunch.isBundledApp
    private(set) var isDenied = false

    override init() {
        super.init()
        guard isAvailable else { return }
        UNUserNotificationCenter.current().delegate = self
        Task { await refreshAuthorization() }
    }

    /// Asks for permission once; macOS remembers the answer afterwards.
    func requestPermission() {
        guard isAvailable else { return }
        Task {
            _ = try? await UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound])
            await refreshAuthorization()
        }
    }

    func post(_ job: Job) {
        guard isAvailable, UserDefaults.standard.bool(forKey: Preferences.notifyOnFinish) else { return }
        let content = Self.content(for: job)
        Task {
            let center = UNUserNotificationCenter.current()
            // The first finished job triggers the permission prompt; the notification waits for the answer.
            guard (try? await center.requestAuthorization(options: [.alert, .sound])) == true else {
                isDenied = true
                return
            }
            try? await center.add(UNNotificationRequest(identifier: job.id, content: content, trigger: nil))
        }
    }

    private func refreshAuthorization() async {
        let settings = await UNUserNotificationCenter.current().notificationSettings()
        isDenied = settings.authorizationStatus == .denied
    }

    private static func content(for job: Job) -> UNMutableNotificationContent {
        let content = UNMutableNotificationContent()
        let name = job.spec.name.isEmpty ? job.id : job.spec.name
        switch job.state {
        case .succeeded: content.title = String(localized: "\(name) finished")
        case .timedOut: content.title = String(localized: "\(name) timed out")
        case .lost: content.title = String(localized: "\(name) was lost")
        default: content.title = String(localized: "\(name) failed")
        }

        var details = [job.spec.project]
        if let device = job.device { details.append(device) }
        if let elapsed = job.elapsed(at: .now) { details.append(Format.clock(elapsed)) }
        if job.state == .failed, let code = job.exitCode { details.append(String(localized: "exit code \(code)")) }
        content.body = details.filter { !$0.isEmpty }.joined(separator: " · ")

        // Successes arrive quietly; only problems make a sound.
        content.sound = job.state.isFailure ? .default : nil
        content.threadIdentifier = job.spec.project
        return content
    }
}

extension JobNotifier: UNUserNotificationCenterDelegate {
    /// The window being open makes the app active; show banners anyway.
    nonisolated func userNotificationCenter(
        _ center: UNUserNotificationCenter, willPresent notification: UNNotification
    ) async -> UNNotificationPresentationOptions {
        [.banner, .list, .sound]
    }
}
