import Foundation

/// Everything that can go wrong when talking to the local agent, reduced to
/// the cases the app treats differently.
public enum BackendError: Error, Sendable, Equatable {
    /// local-api.json is missing, unreadable or invalid: the agent is not set up on this Mac.
    case notConfigured(ConfigProblem)
    /// Nothing answers at the configured address, or it answers too slowly.
    case agentUnreachable
    /// The agent rejected the token (401/403).
    case unauthorized
    /// The agent answered, but cannot reach the hub (502 `hub_unreachable`).
    case hubUnreachable
    /// The route does not exist on this agent version (404, 405 or 501).
    case unavailable
    /// The agent refused a settings change (400 with `fields`); one message per field.
    case refused(fields: [String: String], message: String)
    /// The agent cannot do it now, e.g. clear the cache while a job runs (409).
    case busy
    /// The job cannot run on the device a person chose, whatever they say; the hub names the reason.
    case notPossible(Reason, message: String)
    /// Any other non-2xx answer.
    case server(status: Int, code: String?)
    /// The answer could not be understood.
    case invalidResponse

    public enum ConfigProblem: Sendable, Equatable {
        case missing, unreadable, invalid
    }

    /// Maps a non-2xx status and its body to an error.
    static func from(status: Int, body: Data) -> BackendError {
        let apiError = try? JSONDecoder().decode(APIError.self, from: body)
        if apiError?.code == APIError.hubUnreachable { return .hubUnreachable }
        if status == 400, let apiError, !apiError.fields.isEmpty {
            return .refused(fields: apiError.fields, message: apiError.message)
        }
        if apiError?.code == APIError.notPossible, let apiError, let reason = apiError.reason {
            return .notPossible(reason, message: apiError.message)
        }
        // The hub's own refusals, passed on by the agent, keep their code so the app can say why.
        let code = apiError?.code
        switch (status, code) {
        case (409, nil), (409, "busy"): return .busy
        case (409, _), (403, "forbidden"), (404, "not_found"): return .server(status: status, code: code)
        default: break
        }
        switch status {
        case 401, 403: return .unauthorized
        case 404, 405, 501: return .unavailable
        case 502, 503, 504: return .hubUnreachable
        default: return .server(status: status, code: code)
        }
    }

    /// Maps a transport error (connection refused, timeout, ...) to an error.
    static func from(transport error: any Error) -> any Error {
        if error is CancellationError { return error }
        if let urlError = error as? URLError, urlError.code == .cancelled { return CancellationError() }
        return BackendError.agentUnreachable
    }
}
