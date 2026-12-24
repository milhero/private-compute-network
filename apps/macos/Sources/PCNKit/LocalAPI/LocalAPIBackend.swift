import Foundation

/// Talks to the local pcn-agent over loopback HTTP with the bearer token from
/// local-api.json. The app never talks to the hub directly and never handles
/// certificates; the agent forwards hub routes with its own certificate.
public struct LocalAPIBackend: Backend {
    private let configFile: URL
    private let session: URLSession
    private let streamSession: URLSession

    public init(configFile: URL = LocalAPIConfig.defaultFileURL()) {
        self.init(configFile: configFile, protocolClasses: nil)
    }

    /// `protocolClasses` lets tests answer requests without a network.
    init(configFile: URL, protocolClasses: [AnyClass]?) {
        self.configFile = configFile
        session = Self.makeSession(idleTimeout: 8, protocolClasses: protocolClasses)
        // The event stream may be quiet for a while; a long idle timeout avoids
        // needless reconnects, and a reconnect after it is harmless anyway.
        streamSession = Self.makeSession(idleTimeout: 120, protocolClasses: protocolClasses)
    }

    public func status() async throws -> LocalStatus {
        try decode(LocalStatus.self, from: try await send("GET", "/v1/local/status"))
    }

    public func devices() async throws -> [Device] {
        try decodeList(Device.self, from: try await send("GET", "/v1/devices"))
    }

    /// The newest hundred jobs, and every job still waiting or running however many there are:
    /// the queue page and its badge need the whole queue, not only its newest part.
    public func jobs() async throws -> [Job] {
        let newest = try decodeList(Job.self, from: try await send("GET", "/v1/jobs", query: [URLQueryItem(name: "limit", value: "100")]))
        let open = try decodeList(Job.self, from: try await send("GET", "/v1/jobs", query: [
            URLQueryItem(name: "state", value: "queued,assigned,running"), URLQueryItem(name: "limit", value: "1000"),
        ]))
        let ids = Set(open.map(\.id))
        return open + newest.filter { !ids.contains($0.id) }
    }

    public func setPause(device: String, mode: PauseMode) async throws -> Device? {
        let body = try JSONEncoder().encode(["mode": mode.rawValue])
        let data = try await send("POST", "/v1/devices/\(Self.escape(device))/pause", body: body)
        return try? JSONDecoder.pcn().decode(Device.self, from: data)
    }

    public func wake(device: String) async throws {
        _ = try await send("POST", "/v1/devices/\(Self.escape(device))/wake")
    }

    // MARK: - The window

    public func jobs(_ query: JobQuery) async throws -> [Job] {
        try decodeList(Job.self, from: try await send("GET", "/v1/jobs", query: query.queryItems))
    }

    public func stats(from: Date, to: Date, bucket: StatsBucket, timeZone: String, group: StatsGroup) async throws -> Stats {
        let query = [
            URLQueryItem(name: "from", value: RFC3339.utc(from)),
            URLQueryItem(name: "to", value: RFC3339.utc(to)),
            URLQueryItem(name: "bucket", value: bucket.rawValue),
            URLQueryItem(name: "tz", value: timeZone),
            URLQueryItem(name: "group", value: group.rawValue),
        ]
        return try decode(Stats.self, from: try await send("GET", "/v1/stats", query: query))
    }

    public func measurements(device: String, hours: Int, values: [String]) async throws -> DeviceMeasurements {
        try decode(DeviceMeasurements.self, from: try await send("GET", "/v1/devices/\(Self.escape(device))/measurements", query: [
            URLQueryItem(name: "hours", value: String(hours)),
            URLQueryItem(name: "values", value: values.joined(separator: ",")),
        ]))
    }

    public func log(job: String, offset: Int64) async throws -> LogChunk {
        let data = try await send("GET", "/v1/jobs/\(Self.escape(job))/logs", query: [URLQueryItem(name: "offset", value: String(offset))])
        return LogChunk(text: String(decoding: data, as: UTF8.self), next: offset + Int64(data.count))
    }

    public func followLog(job: String, offset: Int64) -> AsyncThrowingStream<String, any Error> {
        let configFile = configFile
        let session = streamSession
        return AsyncThrowingStream { continuation in
            let task = Task {
                do {
                    let config = try LocalAPIConfig.load(from: configFile)
                    let request = try Self.makeRequest(
                        config: config, method: "GET", path: "/v1/jobs/\(Self.escape(job))/logs",
                        query: [URLQueryItem(name: "offset", value: String(offset)), URLQueryItem(name: "follow", value: "1")])
                    let (bytes, _) = try await Self.open(request, session: session)
                    // Bytes are passed on a line at a time, so a character split across reads stays whole.
                    var line = Data()
                    for try await byte in bytes {
                        line.append(byte)
                        if byte == UInt8(ascii: "\n") {
                            continuation.yield(String(decoding: line, as: UTF8.self))
                            line.removeAll(keepingCapacity: true)
                        }
                    }
                    if !line.isEmpty { continuation.yield(String(decoding: line, as: UTF8.self)) }
                    continuation.finish()
                } catch {
                    continuation.finish(throwing: error is BackendError ? error : BackendError.from(transport: error))
                }
            }
            continuation.onTermination = { _ in task.cancel() }
        }
    }

    public func cancel(job: String) async throws {
        _ = try await send("POST", "/v1/jobs/\(Self.escape(job))/cancel")
    }

    public func place(job: String, _ placement: Placement) async throws {
        // Only what was decided; an empty object leaves the job to the hub.
        var decided: [String: Any] = [:]
        if let device = placement.device { decided["device"] = device }
        if placement.force { decided["force"] = true }
        if placement.first { decided["first"] = true }
        let body = try JSONSerialization.data(withJSONObject: decided, options: .sortedKeys)
        _ = try await send("PUT", "/v1/jobs/\(Self.escape(job))/placement", body: body)
    }

    public func extend(device: String, until: Date) async throws {
        let body = try JSONSerialization.data(withJSONObject: ["until": RFC3339.utc(until)])
        _ = try await send("PUT", "/v1/devices/\(Self.escape(device))/extension", body: body)
    }

    public func endExtension(device: String) async throws {
        _ = try await send("DELETE", "/v1/devices/\(Self.escape(device))/extension")
    }

    public func settings() async throws -> LocalSettings {
        try decode(LocalSettings.self, from: try await send("GET", "/v1/local/settings"))
    }

    public func putSettings(_ update: LocalSettingsUpdate) async throws -> LocalSettings {
        try decode(LocalSettings.self, from: try await send("PUT", "/v1/local/settings", body: update.json()))
    }

    public func clearCache() async throws -> ByteCount {
        struct Freed: Decodable { var freed: ByteCount? }
        let data = try await send("POST", "/v1/local/cache/clear")
        return (try? JSONDecoder.pcn().decode(Freed.self, from: data))?.freed ?? .zero
    }

    public func startRuntime() async throws {
        _ = try await send("POST", "/v1/local/runtime/start")
    }

    public func setAutoWake(device: String, enabled: Bool) async throws {
        let body = try JSONSerialization.data(withJSONObject: ["auto": enabled])
        _ = try await send("PUT", "/v1/devices/\(Self.escape(device))/wake", body: body)
    }

    public func invite(roles: [String]) async throws -> Invitation {
        let body = try JSONSerialization.data(withJSONObject: ["roles": roles])
        return try decode(Invitation.self, from: try await send("POST", "/v1/invitations", body: body))
    }

    public func invitation(id: String) async throws -> Invitation {
        try decode(Invitation.self, from: try await send("GET", "/v1/invitations/\(Self.escape(id))"))
    }

    public func confirm(invitation: String, number: String) async throws -> Invitation {
        let body = try JSONSerialization.data(withJSONObject: ["number": number])
        return try decode(Invitation.self, from: try await send("POST", "/v1/invitations/\(Self.escape(invitation))/confirm", body: body))
    }

    public func withdraw(invitation: String) async throws {
        _ = try await send("DELETE", "/v1/invitations/\(Self.escape(invitation))")
    }

    public func remove(device: String) async throws {
        _ = try await send("DELETE", "/v1/devices/\(Self.escape(device))")
    }

    public func sendPresence(_ report: PresenceReport) async throws {
        _ = try await send("POST", "/v1/local/presence", body: report.json())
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

        let (bytes, _) = try await open(request, session: session)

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

    /// Opens a streamed answer and turns a non-2xx status into a `BackendError`.
    private static func open(_ request: URLRequest, session: URLSession) async throws -> (URLSession.AsyncBytes, HTTPURLResponse) {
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
        return (bytes, http)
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

    private static func makeSession(idleTimeout: TimeInterval, protocolClasses: [AnyClass]?) -> URLSession {
        let configuration = URLSessionConfiguration.ephemeral
        if let protocolClasses { configuration.protocolClasses = protocolClasses }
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
