import Foundation
import Testing
@testable import PCNKit

@Suite("The app's own settings")
struct SettingsTests {
    @Test func theDefaults() {
        let s = AppSettings.load([:])
        #expect(s == AppSettings())
        #expect(s.language == .system && s.formats == .language && s.theme == .system)
        #expect(s.fontSize == .normal)
        #expect(s.showInMenuBar && !s.showInDock)
        #expect(s.notifyOnFail && !s.notifyOnFinish)
        #expect(s.pauseMode == .afterJob && s.wakeTarget == nil)
    }

    /// The menu bar app had one switch for every finished job; a stored choice keeps meaning both.
    @Test(arguments: [true, false])
    func theOldSwitchCarriesOver(old: Bool) {
        let s = AppSettings.load(["notifyOnFinish": old])
        #expect(s.notifyOnFinish == old)
        #expect(s.notifyOnFail == old)
    }

    @Test func aVersionedStoreKeepsBothSwitchesApart() {
        let s = AppSettings.load(["version": AppSettings.currentVersion, "notifyOnFinish": true, "notifyOnFail": false])
        #expect(s.notifyOnFinish && !s.notifyOnFail)
    }

    @Test func whatWasStoredComesBack() {
        var s = AppSettings()
        s.language = .de
        s.formats = .system
        s.theme = .dark
        s.fontSize = .large
        s.showInMenuBar = false
        s.showInDock = true
        s.notifyOnFinish = true
        s.notifyOnFail = false
        s.wakeTarget = "desktop-pc"
        s.pauseMode = .now
        #expect(AppSettings.load(s.values) == s)
        #expect(s.values["version"] as? Int == AppSettings.currentVersion)
        // The keys the menu bar app used before stay the same, so its choices carry over.
        #expect(s.values["pauseMode"] as? String == "now")
        #expect(s.values["wakeTarget"] as? String == "desktop-pc")
    }

    @Test func settledJobsAreKeptOnceAndNotForever() {
        var s = AppSettings()
        s.settle(["a", "b"])
        s.settle(["a"])
        #expect(AppSettings.load(s.values).settled == ["a", "b"])
        s.settle((0..<200).map { "j\($0)" })
        #expect(s.settled.count == 100 && s.settled.last == "j199")
    }

    /// A settings file from before may still name an accent color.
    @Test func unknownValuesFallBack() {
        let s = AppSettings.load(["accent": "green", "theme": "sepia", "language": "fr", "fontSize": 3, "pauseMode": "", "wakeTarget": ""])
        #expect(s.theme == .system)
        #expect(s.language == .system)
        #expect(s.fontSize == .normal)
        #expect(s.pauseMode == .afterJob)
        #expect(s.wakeTarget == nil)
    }

    @Test func turningOffTheLastIconTurnsTheOtherOn() {
        #expect(AppSettings.visibility(menuBar: false, dock: false, changed: .menuBar) == (menuBar: false, dock: true))
        #expect(AppSettings.visibility(menuBar: false, dock: false, changed: .dock) == (menuBar: true, dock: false))
        #expect(AppSettings.visibility(menuBar: false, dock: true, changed: .menuBar) == (menuBar: false, dock: true))
        #expect(AppSettings.visibility(menuBar: true, dock: true, changed: .dock) == (menuBar: true, dock: true))
    }

    @Test func storedIconsNeverBothOff() {
        let s = AppSettings.load(["showInMenuBar": false, "showInDock": false])
        #expect(s.showInMenuBar && !s.showInDock)
    }

    @Test func noticesFollowTheSwitches() {
        var s = AppSettings()
        #expect(s.notifies(.failed) && s.notifies(.timedOut) && s.notifies(.lost))
        #expect(!s.notifies(.succeeded) && !s.notifies(.cancelled))
        s.notifyOnFinish = true
        s.notifyOnFail = false
        #expect(s.notifies(.succeeded) && !s.notifies(.failed))
    }
}
