import Foundation
import Testing
@testable import PCNKit

@Suite("Local API config and errors")
struct LocalAPITests {
    @Test func readsConfig() throws {
        let config = try LocalAPIConfig.parse(#"{"url": "http://127.0.0.1:7444", "token": "s3cr3t"}"#.data)
        #expect(config.url.absoluteString == "http://127.0.0.1:7444")
        #expect(config.token == "s3cr3t")
    }

    @Test(arguments: [
        #"{"url": "http://127.0.0.1:7444"}"#,
        #"{"url": "http://127.0.0.1:7444", "token": ""}"#,
        #"{"url": "ftp://127.0.0.1", "token": "t"}"#,
        #"{"url": "not a url", "token": "t"}"#,
        "garbage",
    ])
    func rejectsInvalidConfig(json: String) {
        #expect(throws: BackendError.notConfigured(.invalid)) { try LocalAPIConfig.parse(json.data) }
    }

    @Test func missingConfigFile() {
        let file = URL(filePath: "/nonexistent-\(UUID().uuidString)/local-api.json")
        #expect(throws: BackendError.notConfigured(.missing)) { try LocalAPIConfig.load(from: file) }
    }

    /// While the agent restarts its file is gone for a moment; the Mac is still set up.
    @Test func missingFileOfASetUpAgent() throws {
        let folder = FileManager.default.temporaryDirectory.appending(path: "pcn test \(UUID().uuidString)")
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: folder) }
        try "name: mac".write(to: folder.appending(path: "agent.yml"), atomically: true, encoding: .utf8)
        #expect(throws: BackendError.agentUnreachable) { try LocalAPIConfig.load(from: folder.appending(path: "local-api.json")) }
    }

    @Test func environmentOverridesConfigPath() {
        let url = LocalAPIConfig.defaultFileURL(environment: ["PCN_LOCAL_API_CONFIG": "/tmp/x.json"])
        #expect(url.path() == "/tmp/x.json")
        let standard = LocalAPIConfig.defaultFileURL(environment: [:])
        #expect(standard.path(percentEncoded: false).hasSuffix("Library/Application Support/Private Compute Network/config/local-api.json"))
    }

    @Test func requestCarriesTokenAndKeepsPathPrefix() throws {
        let config = LocalAPIConfig(url: URL(string: "http://127.0.0.1:7444/pcn/")!, token: "abc")
        let request = try LocalAPIBackend.makeRequest(
            config: config, method: "POST", path: "/v1/devices/\(LocalAPIBackend.escape("my pc/2"))/wake")
        #expect(request.url?.absoluteString == "http://127.0.0.1:7444/pcn/v1/devices/my%20pc%2F2/wake")
        #expect(request.value(forHTTPHeaderField: "Authorization") == "Bearer abc")
        #expect(request.httpMethod == "POST")
    }

    @Test func statusCodesMapToErrors() {
        let hubDown = Fixtures.hubUnreachableError.data
        #expect(BackendError.from(status: 502, body: hubDown) == .hubUnreachable)
        #expect(BackendError.from(status: 502, body: Data()) == .hubUnreachable)
        #expect(BackendError.from(status: 401, body: Data()) == .unauthorized)
        #expect(BackendError.from(status: 404, body: "404 page not found".data) == .unavailable)
        #expect(BackendError.from(status: 501, body: Data()) == .unavailable)
        #expect(BackendError.from(status: 500, body: #"{"code":"internal","message":"boom"}"#.data)
            == .server(status: 500, code: "internal"))
    }

    /// The hub's refusals keep their code, so the app can say why in words.
    @Test func refusalsFromTheHubKeepTheirCode() {
        #expect(BackendError.from(status: 409, body: #"{"code":"not_wakeable","message":"no MAC"}"#.data)
            == .server(status: 409, code: "not_wakeable"))
        #expect(BackendError.from(status: 409, body: #"{"code":"busy","message":"a job is running"}"#.data) == .busy)
        #expect(BackendError.from(status: 409, body: Data()) == .busy)
        #expect(BackendError.from(status: 403, body: #"{"code":"forbidden","message":"no"}"#.data)
            == .server(status: 403, code: "forbidden"))
        #expect(BackendError.from(status: 404, body: #"{"code":"not_found","message":"no such job"}"#.data)
            == .server(status: 404, code: "not_found"))
    }

    @Test func transportErrorsMeanTheAgentIsNotRunning() {
        let refused = BackendError.from(transport: URLError(.cannotConnectToHost))
        #expect(refused as? BackendError == .agentUnreachable)
        #expect(BackendError.from(transport: URLError(.cancelled)) is CancellationError)
    }
}
