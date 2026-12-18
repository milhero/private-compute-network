import Foundation
import Synchronization

/// Answers the app's HTTP requests in tests without a network. Each test registers a reply for
/// its own token, so tests running side by side never see each other's requests.
final class StubProtocol: URLProtocol, @unchecked Sendable {
    struct Reply: Sendable {
        var status = 200
        /// The body, delivered piece by piece, as a stream would arrive.
        var chunks: [Data] = []
    }

    struct Seen: Sendable {
        var method: String
        var url: URL
        var body: Data
    }

    private static let replies = Mutex<[String: @Sendable (Seen) -> Reply]>([:])
    private static let seen = Mutex<[String: [Seen]]>([:])

    static func register(token: String, reply: @escaping @Sendable (Seen) -> Reply) {
        replies.withLock { $0[token] = reply }
    }

    static func requests(token: String) -> [Seen] {
        seen.withLock { $0[token] ?? [] }
    }

    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

    override func startLoading() {
        guard let url = request.url else { return }
        let token = (request.value(forHTTPHeaderField: "Authorization") ?? "").replacingOccurrences(of: "Bearer ", with: "")
        let body = request.httpBody ?? request.httpBodyStream.map(Self.read) ?? Data()
        let seen = Seen(method: request.httpMethod ?? "GET", url: url, body: body)
        Self.seen.withLock { $0[token, default: []].append(seen) }
        let reply = Self.replies.withLock { $0[token] }?(seen) ?? Reply(status: 404)
        let response = HTTPURLResponse(url: url, statusCode: reply.status, httpVersion: "HTTP/1.1", headerFields: nil)!
        client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
        for chunk in reply.chunks { client?.urlProtocol(self, didLoad: chunk) }
        client?.urlProtocolDidFinishLoading(self)
    }

    override func stopLoading() {}

    private static func read(_ stream: InputStream) -> Data {
        stream.open()
        defer { stream.close() }
        var data = Data()
        var buffer = [UInt8](repeating: 0, count: 4096)
        while stream.hasBytesAvailable {
            let n = stream.read(&buffer, maxLength: buffer.count)
            if n <= 0 { break }
            data.append(buffer, count: n)
        }
        return data
    }
}
