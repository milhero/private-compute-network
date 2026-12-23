import Foundation
import Testing
@testable import PCNKit

@Suite("Menu bar state")
struct MenuBarStateTests {
    private func status(
        hub: Bool = true, paused: PauseMode = .off, blocked: String? = nil, running: [Job] = []
    ) -> LocalStatus {
        LocalStatus(device: "macbook-pro", hubReachable: hub, paused: paused, blocked: blocked, running: running)
    }

    private let job = Job(id: "j-1", state: .running)

    private func derive(
        _ status: LocalStatus?, connection: ConnectionState = .connected, hub: Bool = true, deviceRunning: Bool = false
    ) -> MenuBarState {
        MenuBarState.derive(connection: connection, hubReachable: hub, thisMac: status, runningOnThisMac: deviceRunning)
    }

    @Test func agentProblemsShowAgentNotRunning() {
        for connection in [ConnectionState.notConfigured(.ready), .agentUnreachable, .unauthorized, .agentError] {
            #expect(derive(status(), connection: connection, hub: false) == .agentNotRunning)
        }
    }

    @Test func startingLooksIdle() {
        #expect(derive(nil, connection: .starting, hub: false) == .idle)
    }

    @Test func connectedWithoutStatusIsTreatedAsAgentProblem() {
        #expect(derive(nil) == .agentNotRunning)
    }

    @Test func hubUnreachableWinsOverEverythingThisMacDoes() {
        #expect(derive(status(hub: false, paused: .now, running: [job]), hub: false) == .hubUnreachable)
    }

    @Test func computingFromStatus() {
        #expect(derive(status(running: [job])) == .computing)
    }

    @Test func computingFromDeviceList() {
        // A job.updated event can arrive before the next status poll.
        #expect(derive(status(), deviceRunning: true) == .computing)
    }

    @Test func pausedAfterJobKeepsComputingUntilTheJobEnds() {
        #expect(derive(status(paused: .afterJob, running: [job])) == .computing)
        #expect(derive(status(paused: .afterJob)) == .paused)
    }

    @Test func pausedWinsOverBlocked() {
        #expect(derive(status(paused: .now, blocked: "on battery")) == .paused)
    }

    @Test func blocked() {
        #expect(derive(status(blocked: "on battery")) == .blocked)
    }

    @Test func idle() {
        #expect(derive(status()) == .idle)
    }

    @Test func deviceActivity() {
        var device = Device(name: "pc", online: true)
        #expect(DeviceActivity(device) == .idle)
        device.blocked = "gaming"
        #expect(DeviceActivity(device) == .blocked)
        device.paused = .afterJob
        #expect(DeviceActivity(device) == .paused)
        device.running = ["j-1"]
        #expect(DeviceActivity(device) == .computing)
        device.online = false
        #expect(DeviceActivity(device) == .offline)
    }

    @Test func backoffDoublesUpToTheCap() {
        #expect((0..<7).map { Backoff.delay(attempt: $0) } == [1, 2, 4, 8, 16, 30, 30])
        #expect(Backoff.delay(attempt: 1000) == 30)
        #expect(Backoff.delay(attempt: -1) == 1)
    }
}

@Suite("The menu bar icon")
struct MenuBarIconTests {
    /// Hollow when ready, filled while computing, faded while not taking jobs, "!" on a problem.
    @Test func everyStateHasItsImage() {
        #expect(MenuBarState.idle.iconName == "idle")
        #expect(MenuBarState.computing.iconName == "computing")
        #expect(MenuBarState.paused.iconName == "dimmed")
        #expect(MenuBarState.blocked.iconName == "dimmed")
        #expect(MenuBarState.hubUnreachable.iconName == "problem")
        #expect(MenuBarState.agentNotRunning.iconName == "problem")
    }

    @Test func everyImageIsInTheResources() throws {
        let folder = URL(filePath: #filePath).deletingLastPathComponent().appending(path: "../../Resources/MenuBar").standardized
        for state in MenuBarState.allCases {
            for suffix in ["", "@2x"] {
                #expect(FileManager.default.fileExists(atPath: folder.appending(path: "\(state.iconName)\(suffix).png").path(percentEncoded: false)))
            }
        }
    }
}
