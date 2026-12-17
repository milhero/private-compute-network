import Foundation

/// Talks to the local pcn-agent over loopback HTTP with the bearer token from
/// local-api.json. The app never talks to the hub directly and never handles
/// certificates; the agent forwards hub routes with its own certificate.
public struct LocalAPIBackend: Backend {
    private let configFile: URL
    private let session: URLSession
    private let streamSession: URLSession

    public init(configFile: URL = LocalAPIConfig.defaultFileURL()) {
        self.configFile = configFile
        session = Self.makeSession(idleTimeout: 8)
        // The event stream may be quiet for a while; a long idle timeout avoids
        // needless reconnects, and a reconnect after it is harmless anyway.
        streamSession = Self.makeSession(idleTimeout: 120)
    }

    public func status() async throws -> LocalStatus {
        try decode(LocalStatus.self, from: try await send("GET", "/v1/local/status"))
    }

    public func devices() async throws -> [Device] {
        try decodeList(Device.self, from: try await send("GET", "/v1/devices"))
    }

    public func jobs() async throws -> [Job] {
        let query = [URLQueryItem(name: "limit", value: "100")]
        return try decodeList(Job.self, from: try await send("GET", "/v1/jobs", query: query))
    }

    public func setPause(device: String, mode: PauseMode) async throws -> Device? {
        let body = try JSONEncoder().encode(["mode": mode.rawValue])
        let data = try await send("POST", "/v1/devices/\(Self.escape(device))/pause", body: body)
        return try? JSONDecoder.pcn().decode(Device.self, from: data)
    }

    public func wake(device: String) async throws {
        _ = try await send("POST", "/v1/devices/\(Self.escape(device))/wake")
    }

    public func liveUpdates() -> AsyncThrowingStream<LiveUpdate, any Error> {
        let configFile = configFile
        let session = streamSession
        return AsyncThrowingStream { continuation in
            let task = Task {
                do {
                    try await Self.stream(configFile: configFile, session: session) { continuation.yield($0) }
                    continuation.finish()
                } catch {
                    continuation.finish(throwing: error)
                }
            }
            continuation.onTermination = { _ in task.cancel() }
        }
    }

    // MARK: - Event stream

    private static func stream(
        configFile: URL,
        session: URLSession,
        yield: @Sendable (LiveUpdate) -> Void
    ) async throws {
        let config = try LocalAPIConfig.load(from: configFile)
        var request = try makeRequest(config: config, method: "GET", path: "/v1/events")
        request.setValue("text/event-stream", forHTTPHeaderField: "Accept")

        let bytes: URLSession.AsyncBytes
        let response: URLResponse
        do {
            (bytes, response) = try await session.bytes(for: request)
        } catch {
            throw BackendError.from(transport: error)
        }
        guard let http = response as? HTTPURLResponse else { throw BackendError.invalidResponse }
        guard (200..<300).contains(http.statusCode) else {
            // Read just enough of the body to find an APIError code.
            var body = Data()
            for try await byte in bytes {
                body.append(byte)
                if body.count >= 4096 { break }
            }
            throw BackendError.from(status: http.statusCode, body: body)
        }

        yield(.opened)
        var lines = LineSplitter()
        var parser = SSEParser()
        let decoder = JSONDecoder.pcn()
        do {
            for try await byte in bytes {
                guard let line = lines.feed(byte), let message = parser.feed(line: line) else { continue }
                // Messages that are not events (or that this version cannot read) are skipped.
                guard var event = try? decoder.decode(Event.self, from: Data(message.data.utf8)) else { continue }
                if case .other("") = event.kind { event.kind = Event.Kind(message.event) }
                yield(.event(event))
            }
        } catch {
            throw BackendError.from(transport: error)
        }
    }

    // MARK: - Requests

    private func send(_ method: String, _ path: String, query: [URLQueryItem] = [], body: Data? = nil) async throws -> Data {
        let config = try LocalAPIConfig.load(from: configFile)
        var request = try Self.makeRequest(config: config, method: method, path: path, query: query)
        if let body {
            request.httpBody = body
            request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        }

        let data: Data
        let response: URLResponse
        do {
            (data, response) = try await session.data(for: request)
        } catch {
            throw BackendError.from(transport: error)
        }
        guard let http = response as? HTTPURLResponse else { throw BackendError.invalidResponse }
        guard (200..<300).contains(http.statusCode) else {
            throw BackendError.from(status: http.statusCode, body: data)
        }
        return data
    }

    private func decode<T: Decodable>(_ type: T.Type, from data: Data) throws -> T {
        do { return try JSONDecoder.pcn().decode(type, from: data) } catch { throw BackendError.invalidResponse }
    }

    /// Go encodes an empty list as `null`; that is read as an empty list here.
    private func decodeList<T: Decodable>(_ type: T.Type, from data: Data) throws -> [T] {
        try decode(LossyList<T>?.self, from: data)?.elements ?? []
    }

    static func makeRequest(
        config: LocalAPIConfig, method: String, path: String, query: [URLQueryItem] = []
    ) throws -> URLRequest {
        guard var components = URLComponents(url: config.url, resolvingAgainstBaseURL: false) else {
            throw BackendError.notConfigured(.invalid)
        }
        // Keep a path prefix of the configured URL, if there is one.
        var base = components.percentEncodedPath
        if base.hasSuffix("/") { base.removeLast() }
        components.percentEncodedPath = base + path
        components.queryItems = query.isEmpty ? nil : query
        guard let url = components.url else { throw BackendError.notConfigured(.invalid) }

        var request = URLRequest(url: url)
        request.httpMethod = method
        request.setValue("Bearer \(config.token)", forHTTPHeaderField: "Authorization")
        request.setValue("application/json", forHTTPHeaderField: "Accept")
        return request
    }

    /// Percent-encodes a device name for use as one path segment.
    static func escape(_ segment: String) -> String {
        var allowed = CharacterSet.urlPathAllowed
        allowed.remove("/")
        return segment.addingPercentEncoding(withAllowedCharacters: allowed) ?? segment
    }

    private static func makeSession(idleTimeout: TimeInterval) -> URLSession {
        let configuration = URLSessionConfiguration.ephemeral
        configuration.timeoutIntervalForRequest = idleTimeout
        configuration.requestCachePolicy = .reloadIgnoringLocalCacheData
        configuration.urlCache = nil
        configuration.httpCookieStorage = nil
        configuration.waitsForConnectivity = false
        // An empty proxy dictionary keeps loopback traffic away from any system proxy.
        configuration.connectionProxyDictionary = [:]
        return URLSession(configuration: configuration)
    }
}
