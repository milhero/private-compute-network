import Foundation

/// UserDefaults keys of the few settings the app keeps.
enum Preferences {
    static let notifyOnFinish = "notifyOnFinish"
    /// The pause mode the switch uses: "now" or "after-job".
    static let pauseMode = "pauseMode"
    /// Name of the device "Wake PC" acts on; empty means the first candidate.
    static let wakeTarget = "wakeTarget"

    static func registerDefaults() {
        UserDefaults.standard.register(defaults: [notifyOnFinish: true])
    }
}
