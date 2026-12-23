import Foundation
import Testing
@testable import PCNKit

/// A hub with one invitation, answered when the test says so.
private actor InvitingBackend: Backend {
    static let number = "123456"
    private var current: Invitation?
    private var failure: BackendError?
    private(set) var roles: [String] = []
    private(set) var withdrawn: [String] = []

    func fail(with error: BackendError?) { failure = error }
    func answer() {
        current?.state = .answered
        current?.device = "air"
        current?.system = "macOS"
    }
    func forget() { current = nil }

    func invite(roles: [String]) async throws -> Invitation {
        if let failure { throw failure }
        self.roles = roles
        let made = Invitation(id: "i1", code: "U43A-E37M-YF3U-IAM5", triesLeft: 3)
        current = made
        return made
    }

    func invitation(id: String) async throws -> Invitation {
        if let failure { throw failure }
        guard var seen = current else { throw BackendError.server(status: 404, code: "not_found") }
        seen.code = nil
        return seen
    }

    func confirm(invitation: String, number: String) async throws -> Invitation {
        if let failure { throw failure }
        guard var seen = current else { throw BackendError.server(status: 404, code: "not_found") }
        if number != Self.number {
            seen.triesLeft -= 1
            if seen.triesLeft == 0 { seen.state = .refused }
            current = seen
            throw BackendError.server(status: 409, code: "wrong_number")
        }
        seen.state = .confirmed
        current = seen
        return seen
    }

    func withdraw(invitation: String) async throws { withdrawn.append(invitation) }

    func status() async throws -> LocalStatus { throw BackendError.agentUnreachable }
    func devices() async throws -> [Device] { [] }
    func jobs() async throws -> [Job] { [] }
    func setPause(device: String, mode: PauseMode) async throws -> Device? { nil }
    func wake(device: String) async throws {}
    nonisolated func liveUpdates() -> AsyncThrowingStream<LiveUpdate, any Error> { AsyncThrowingStream { $0.finish() } }
}

@MainActor
@Suite("Letting a device in")
struct DeviceInvitationTests {
    private let hub = InvitingBackend()

    private func invitation(at address: String? = "https://pcn-1a2b3c4d.local:7443") -> DeviceInvitation {
        DeviceInvitation(backend: hub, hub: address)
    }

    @Test func aDeviceIsLetInByItsNumber() async throws {
        let invitation = invitation()
        invitation.managing = true
        await invitation.start()
        #expect(await hub.roles == ["agent", "client", "admin"])
        #expect(invitation.command == "pcn-agent join U43A-E37M-YF3U-IAM5")

        // Looking again keeps the code, which only the first answer has.
        await invitation.look()
        #expect(invitation.command != nil)

        await hub.answer()
        await invitation.look()
        guard case .number(let waiting) = invitation.step else { Issue.record("\(invitation.step)"); return }
        #expect(waiting.device == "air")

        await invitation.confirm("123 456")
        guard case .done = invitation.step else { Issue.record("\(invitation.step)"); return }
        await invitation.close()
        #expect(await hub.withdrawn.isEmpty)
    }

    @Test func threeWrongNumbersEndTheInvitation() async {
        let invitation = invitation()
        await invitation.start()
        await hub.answer()
        await invitation.look()
        for left in [2, 1] {
            await invitation.confirm("000000")
            #expect(invitation.wrong)
            guard case .number(let waiting) = invitation.step else { Issue.record("\(invitation.step)"); return }
            #expect(waiting.triesLeft == left)
        }
        await invitation.confirm("000000")
        #expect(invitation.step == .refused)
        await invitation.start()
        #expect(!invitation.wrong)
        #expect(invitation.command != nil)
    }

    @Test func aHubThatIsAwayForAMomentChangesNothing() async {
        let invitation = invitation()
        await invitation.start()
        await hub.fail(with: .hubUnreachable)
        await invitation.look()
        #expect(invitation.command != nil)
        await hub.fail(with: nil)
        await hub.forget()
        await invitation.look()
        #expect(invitation.step == .expired)
    }

    @Test func aRefusalIsShownAndCanBeTriedAgain() async {
        let invitation = invitation()
        await hub.fail(with: .server(status: 403, code: "forbidden"))
        await invitation.start()
        #expect(invitation.step == .purpose)
        #expect(invitation.problem as? BackendError == .server(status: 403, code: "forbidden"))
        await hub.fail(with: nil)
        await invitation.start()
        #expect(invitation.problem == nil)
        #expect(invitation.command != nil)
    }

    @Test func closingWithdrawsAnOpenInvitation() async {
        let open = invitation()
        await open.start()
        await open.close()
        #expect(await hub.withdrawn == ["i1"])
        // Closed before the hub had answered the request.
        let early = invitation()
        await early.close()
        #expect(await hub.withdrawn == ["i1"])
        await early.start()
        #expect(await hub.withdrawn == ["i1", "i1"])
    }

    @Test func theCommandNamesAHubThatIsNotFoundByName() async {
        let invitation = invitation(at: "https://10.0.0.1:7443")
        invitation.purpose = .send
        await invitation.start()
        #expect(invitation.command == "pcn join U43A-E37M-YF3U-IAM5 --hub https://10.0.0.1:7443")
        for other in ["https://pcn-1a2b3c4d.local.example.org:7443", "https://pcn-xyz.local", "nonsense"] {
            #expect(!DeviceInvitation.isFoundByName(other))
        }
    }

    @Test func homeAssistantGetsTheCodeAlone() async {
        let invitation = invitation(at: "https://10.0.0.1:7443")
        invitation.purpose = .homeAssistant
        await invitation.start()
        #expect(invitation.command == "U43A-E37M-YF3U-IAM5")
        #expect(invitation.address == "https://10.0.0.1:7443")
    }

    @Test func onlyComputersToWorkOnMayManage() {
        #expect(DevicePurpose.run.roles(managing: true) == ["agent"])
        #expect(DevicePurpose.runApp.roles(managing: true) == ["agent", "operator"])
        #expect(DevicePurpose.send.roles(managing: true) == ["client", "admin"])
        #expect(DevicePurpose.both.roles(managing: false) == ["agent", "client"])
        #expect(DevicePurpose.homeAssistant.roles(managing: true) == ["observer"])
    }

    @Test func aNumberHasSixDigits() {
        #expect(DeviceInvitation.number(" 012 345 ") == "012345")
        for bad in ["", "12345", "1234567", "12345a", "١٢٣٤٥٦"] { #expect(DeviceInvitation.number(bad) == nil) }
    }

    @Test func theRoutes() async throws {
        let answer = #"{"id": "a b", "state": "answered", "device": "air", "system": "macOS", "replaces": true, "tries_left": 3, "expires": "2026-12-23T18:00:00Z"}"#
        let agent = try StubAgent { seen in seen.method == "DELETE" ? .init(status: 204) : .init(chunks: [answer.data]) }
        let made = try await agent.backend.invite(roles: ["agent"])
        #expect(made == Invitation(id: "a b", state: .answered, device: "air", system: "macOS", replaces: true, triesLeft: 3,
                                   expires: RFC3339.parse("2026-12-23T18:00:00Z")))
        _ = try await agent.backend.invitation(id: "a b")
        _ = try await agent.backend.confirm(invitation: "a b", number: "123456")
        try await agent.backend.withdraw(invitation: "a b")
        try await agent.backend.remove(device: "air")
        #expect(agent.requests.map { "\($0.method) \($0.url.path(percentEncoded: true)) \(String(decoding: $0.body, as: UTF8.self))" } == [
            #"POST /v1/invitations {"roles":["agent"]}"#,
            "GET /v1/invitations/a%20b ",
            #"POST /v1/invitations/a%20b/confirm {"number":"123456"}"#,
            "DELETE /v1/invitations/a%20b ",
            "DELETE /v1/devices/air ",
        ])
    }
}
