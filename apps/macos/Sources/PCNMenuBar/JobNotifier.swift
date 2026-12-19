import Foundation
import Observation
import PCNKit
import UserNotifications

/// Posts a notification when a job fails or succeeds, as the user chose in the settings.
/// Notifications need an app bundle, so this does nothing under `swift run`.
@MainActor
@Observable
final class JobNotifier: NSObject {
    let isAvailable = AppLaunch.isBundledApp
    private(set) var isDenied = false
    private let settings: SettingsStore

    init(settings: SettingsStore) {
        self.settings = settings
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
        guard isAvailable, settings.settings.notifies(job.state) else { return }
        let content = self.content(for: job)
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

    private func content(for job: Job) -> UNMutableNotificationContent {
        let content = UNMutableNotificationContent()
        let note = settings.texts.notification(for: job, now: .now)
        content.title = note.title
        content.body = note.body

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
