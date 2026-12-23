import Foundation
import Observation

/// Lets one new device in, step by step: what it is for, the command to run on it, the number it
/// shows. The view calls `look()` about once a second while it is open, and `close()` at the end.
@MainActor
@Observable
public final class DeviceInvitation: Identifiable {
    public enum Step: Sendable, Equatable {
        case purpose
        /// The invitation is made; its code goes to the new device.
        case code(Invitation)
        /// The new device waits and shows a number.
        case number(Invitation)
        case done(Invitation)
        case expired
        /// Too many wrong numbers.
        case refused
    }

    public private(set) var step: Step = .purpose
    /// A request that changes something is on its way.
    public private(set) var busy = false
    /// The last number was not the one the device shows.
    public private(set) var wrong = false
    public private(set) var problem: (any Error)?
    public var purpose: DevicePurpose = .both
    /// The new device may add and remove devices, too.
    public var managing = false

    private let backend: any Backend
    private let hub: String?
    @ObservationIgnored private var closed = false

    /// `hub` is the hub's address as this device knows it.
    public init(backend: any Backend, hub: String?) {
        self.backend = backend
        self.hub = hub
    }

    /// What to run on the new device, or the code alone where a program asks for it.
    public var command: String? {
        guard case .code(let invitation) = step, let code = invitation.code else { return nil }
        guard let program = purpose.program else { return code }
        return "\(program) join \(code)" + (address.map { " --hub \($0)" } ?? "")
    }

    /// The hub's address when a new device does not find it alone.
    public var address: String? {
        guard let hub, !Self.isFoundByName(hub) else { return nil }
        return hub
    }

    /// Makes an invitation, also a new one after the last has ended.
    public func start() async {
        switch step {
        case .purpose, .expired, .refused: break
        default: return
        }
        guard !busy else { return }
        begin()
        defer { busy = false }
        do {
            let made = try await backend.invite(roles: purpose.roles(managing: managing))
            step = .code(made)
            // Closed while the hub was answering: nobody could use this one.
            if closed { try? await backend.withdraw(invitation: made.id) }
        } catch {
            problem = error
        }
    }

    /// Asks the hub how far the new device is.
    public func look() async {
        guard let id = waiting?.id, !busy else { return }
        do {
            let seen = try await backend.invitation(id: id)
            // The number may have been sent, or the dialog closed, in the meantime.
            guard waiting?.id == id, !busy else { return }
            show(seen)
        } catch BackendError.server(_, "not_found") {
            if waiting?.id == id, !busy { step = .expired }
        } catch {
            // The hub or the agent is away for a moment; the next look asks again.
        }
    }

    public func confirm(_ text: String) async {
        guard case .number(let invitation) = step, let number = Self.number(text), !busy else { return }
        begin()
        defer { busy = false }
        do {
            step = .done(try await backend.confirm(invitation: invitation.id, number: number))
        } catch BackendError.server(_, "wrong_number") {
            wrong = true
            // The answer does not say how many tries are left.
            if let seen = try? await backend.invitation(id: invitation.id) { show(seen) }
        } catch BackendError.server(_, "not_found") {
            step = .expired
        } catch {
            problem = error
        }
    }

    /// Call when the dialog closes: an invitation nobody waits for any more is withdrawn.
    public func close() async {
        closed = true
        if let id = waiting?.id { try? await backend.withdraw(invitation: id) }
    }

    /// The six digits in what was typed; nil while it is not a number yet.
    public nonisolated static func number(_ text: String) -> String? {
        let digits = text.filter { !$0.isWhitespace }
        return digits.count == 6 && digits.allSatisfy { $0.isASCII && $0.isNumber } ? digits : nil
    }

    /// Whether a new device on the same network finds the hub alone, by a name like pcn-1a2b3c4d.local.
    nonisolated static func isFoundByName(_ hub: String) -> Bool {
        URL(string: hub)?.host()?.lowercased().wholeMatch(of: #/pcn-[0-9a-f]{8}\.local\.?/#) != nil
    }

    private var waiting: Invitation? {
        switch step {
        case .code(let invitation), .number(let invitation): invitation
        default: nil
        }
    }

    private func show(_ seen: Invitation) {
        switch seen.state {
        case .open: break // keeps the code, which only the first answer has
        case .answered: step = .number(seen)
        case .confirmed: step = .done(seen) // somebody typed the number elsewhere
        case .refused: step = .refused
        }
    }

    private func begin() {
        busy = true
        wrong = false
        problem = nil
    }
}
