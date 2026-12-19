import CoreGraphics
import Foundation
import Synchronization
import Testing
@testable import PCNKit

/// A presence source that answers what the test says, or fails.
private final class FakeSource: PresenceSource {
    let answer: PresenceReport?
    init(_ answer: PresenceReport?) { self.answer = answer }
    func sample() -> PresenceReport? { answer }
}

@Suite("The presence report")
struct PresenceTests {
    @Test func theReportIsWhatTheAgentExpects() throws {
        let json = try JSONSerialization.jsonObject(with: PresenceReport(fullscreen: true, idle: 90.7).json()) as? [String: Any]
        #expect(json?["fullscreen"] as? Bool == true)
        #expect(json?["idle"] as? String == "90s")
        // The Mac agent measures its own load.
        #expect(json?["host_cpu_percent"] == nil)
        #expect(json?.count == 2)
    }

    @Test func aReachableAgentGetsTheReport() async throws {
        let agent = try StubAgent { _ in StubProtocol.Reply(status: 204) }
        let reporter = PresenceReporter(backend: agent.backend, source: FakeSource(PresenceReport(fullscreen: false, idle: 5)),
                                        isAgentReachable: { true })
        #expect(await reporter.reportOnce())
        let sent = try #require(agent.requests.single)
        #expect(sent.method == "POST" && sent.url.path == "/v1/local/presence")
        #expect(String(decoding: sent.body, as: UTF8.self) == #"{"fullscreen":false,"idle":"5s"}"#)
    }

    @Test func nothingIsSentWhileTheAgentIsAway() async throws {
        let agent = try StubAgent { _ in StubProtocol.Reply(status: 204) }
        let reporter = PresenceReporter(backend: agent.backend, source: FakeSource(PresenceReport(fullscreen: false, idle: 5)),
                                        isAgentReachable: { false })
        #expect(await reporter.reportOnce() == false)
        #expect(agent.requests.isEmpty)
    }

    @Test func aSourceThatCannotReadSendsNothing() async throws {
        let agent = try StubAgent { _ in StubProtocol.Reply(status: 204) }
        let reporter = PresenceReporter(backend: agent.backend, source: FakeSource(nil), isAgentReachable: { true })
        #expect(await reporter.reportOnce() == false)
        #expect(agent.requests.isEmpty)
    }

    @Test func aRefusalIsNoFailureOfTheApp() async throws {
        let agent = try StubAgent { _ in StubProtocol.Reply(status: 404) }
        let reporter = PresenceReporter(backend: agent.backend, source: FakeSource(PresenceReport(fullscreen: true, idle: 0)),
                                        isAgentReachable: { true })
        #expect(await reporter.reportOnce() == false)
        #expect(agent.requests.count == 1)
    }

    @Test func aWindowThatCoversAScreenIsFullscreen() {
        let screens = [CGRect(x: 0, y: 0, width: 1512, height: 982), CGRect(x: 1512, y: -200, width: 2560, height: 1440)]
        #expect(FullscreenCheck.covers(windows: [CGRect(x: 1512, y: -200, width: 2560, height: 1440)], screens: screens))
        #expect(FullscreenCheck.covers(windows: [CGRect(x: -1, y: -1, width: 1514, height: 984)], screens: screens))
        // A maximised window leaves the menu bar free; that is work, not a game.
        #expect(!FullscreenCheck.covers(windows: [CGRect(x: 0, y: 33, width: 1512, height: 949)], screens: screens))
        #expect(!FullscreenCheck.covers(windows: [], screens: screens))
        #expect(!FullscreenCheck.covers(windows: [CGRect(x: 0, y: 0, width: 1512, height: 982)], screens: []))
    }
}
