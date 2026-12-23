import Foundation

/// Address and token of the local agent's API, written by pcn-agent to
/// `<config>/local-api.json` (mode 0600): `{"url": "http://127.0.0.1:7444", "token": "..."}`.
public struct LocalAPIConfig: Sendable, Equatable {
    public var url: URL
    public var token: String

    public init(url: URL, token: String) {
        self.url = url
        self.token = token
    }

    /// `~/Library/Application Support/Private Compute Network/config/local-api.json`,
    /// or the path in `PCN_LOCAL_API_CONFIG` (useful for development).
    public static func defaultFileURL(environment: [String: String] = ProcessInfo.processInfo.environment) -> URL {
        if let override = environment["PCN_LOCAL_API_CONFIG"], !override.isEmpty {
            return URL(filePath: (override as NSString).expandingTildeInPath)
        }
        return FileManager.default.homeDirectoryForCurrentUser
            .appending(path: "Library/Application Support/Private Compute Network/config/local-api.json")
    }

    /// Reads and validates the file. Throws `BackendError.notConfigured` when it is missing or unusable.
    /// The agent removes it when it stops: next to an `agent.yml` a missing file means a set-up agent
    /// that does not run right now, for the seconds of a restart above all.
    public static func load(from file: URL) throws(BackendError) -> LocalAPIConfig {
        let data: Data
        do {
            data = try Data(contentsOf: file)
        } catch let error as CocoaError where error.code == .fileReadNoSuchFile {
            let agent = file.deletingLastPathComponent().appending(path: "agent.yml")
            throw FileManager.default.fileExists(atPath: agent.path(percentEncoded: false))
                ? .agentUnreachable : .notConfigured(.missing)
        } catch {
            throw .notConfigured(.unreadable)
        }
        return try parse(data)
    }

    static func parse(_ data: Data) throws(BackendError) -> LocalAPIConfig {
        struct File: Decodable {
            var url: String
            var token: String
        }
        guard let file = try? JSONDecoder().decode(File.self, from: data),
              let url = URL(string: file.url),
              url.scheme == "http" || url.scheme == "https",
              url.host() != nil,
              !file.token.isEmpty
        else { throw .notConfigured(.invalid) }
        return LocalAPIConfig(url: url, token: file.token)
    }
}
