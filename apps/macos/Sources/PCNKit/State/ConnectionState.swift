import Foundation

/// How well the app can talk to the local agent.
public enum ConnectionState: Sendable, Equatable {
    /// No answer yet (only right after launch).
    case starting
    /// There is no agent on this Mac, and this is what can be done about it.
    case notConfigured(SetupState)
    /// Nothing answers at the configured address: the agent is not running.
    case agentUnreachable
    /// The agent rejected the token from local-api.json.
    case unauthorized
    /// The agent answered with something unexpected.
    case agentError
    /// The agent answers. Whether the hub is reachable is reported separately.
    case connected
}
