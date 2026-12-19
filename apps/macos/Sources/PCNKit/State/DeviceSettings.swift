import Foundation
import Observation

/// This Mac's settings as the local agent keeps them: what work it takes while someone uses the
/// Mac, its limits and its cache. A change goes to the agent at once; the agent's answer is what
/// is shown. A refusal keeps the stored value and is kept per field, so the page can put the
/// control back and say below it what the agent allows.
@MainActor
@Observable
public final class DeviceSettings {
    public private(set) var settings: LocalSettings?
    /// Why the settings could not be read; nil once they were.
    public private(set) var loadError: (any Error)?
    /// Goes up whenever the settings were answered again, also after a refusal: controls that
    /// show a draft value read it anew then.
    public private(set) var revision = 0
    private var problems: [String: any Error] = [:]
    private let backend: any Backend

    public init(backend: any Backend) {
        self.backend = backend
    }

    /// Why the last change of `field` (the agent's name, e.g. "limits.cpus") was not saved.
    public func problem(_ field: String) -> (any Error)? { problems[field] }

    public func load() async {
        do {
            settings = try await backend.settings()
            loadError = nil
        } catch {
            loadError = error
        }
        revision += 1
    }

    /// Sends one change. True when the agent saved it.
    @discardableResult
    public func send(_ update: LocalSettingsUpdate, field: String) async -> Bool {
        defer { revision += 1 }
        do {
            settings = try await backend.putSettings(update)
            problems[field] = nil
            return true
        } catch {
            problems[field] = error
            return false
        }
    }

    public enum CacheResult: Equatable, Sendable {
        case freed(ByteCount)
        /// A job runs on this Mac; the cache can be cleared when it is done.
        case busy
        case failed(BackendError)
    }

    /// Empties the job cache, then reads the settings again for the new figure in use.
    public func clearCache() async -> CacheResult {
        do {
            let freed = try await backend.clearCache()
            await load()
            return .freed(freed)
        } catch BackendError.busy {
            return .busy
        } catch let error as BackendError {
            return .failed(error)
        } catch {
            return .failed(.agentUnreachable)
        }
    }
}
