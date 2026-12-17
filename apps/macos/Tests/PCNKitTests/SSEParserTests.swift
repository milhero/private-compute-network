import Foundation
import Testing
@testable import PCNKit

@Suite("Server-Sent Events")
struct SSEParserTests {
    /// Runs raw stream text through the line splitter and the parser.
    private func messages(_ raw: String) -> [SSEMessage] {
        var lines = LineSplitter()
        var parser = SSEParser()
        return lines.feed(Array(raw.utf8)).compactMap { parser.feed(line: $0) }
    }

    @Test func singleEvent() {
        let result = messages("event: job.updated\ndata: {\"type\":\"job.updated\"}\n\n")
        #expect(result == [SSEMessage(event: "job.updated", data: #"{"type":"job.updated"}"#)])
    }

    @Test func defaultsToMessageEvent() {
        #expect(messages("data: hello\n\n").first?.event == "message")
    }

    @Test func multipleDataLinesAreJoined() {
        #expect(messages("data: first\ndata: second\n\n").first?.data == "first\nsecond")
    }

    @Test func commentsAreIgnored() {
        let result = messages(": keep-alive\n\n: ping\ndata: x\n\n")
        #expect(result.map(\.data) == ["x"])
    }

    @Test func onlyOneLeadingSpaceIsRemoved() {
        #expect(messages("data:  two spaces\n\n").first?.data == " two spaces")
        #expect(messages("data:no space\n\n").first?.data == "no space")
    }

    @Test func fieldWithoutColonHasEmptyValue() {
        #expect(messages("data\n\n").first?.data == "")
    }

    @Test func blockWithoutDataIsNotDispatched() {
        #expect(messages("event: job.updated\n\n").isEmpty)
    }

    @Test func eventNameResetsAfterDispatch() {
        let result = messages("event: device.updated\ndata: a\n\ndata: b\n\n")
        #expect(result.map(\.event) == ["device.updated", "message"])
    }

    @Test func idPersistsAndRetryIsRead() {
        let result = messages("id: 7\nretry: 2500\ndata: a\n\ndata: b\n\n")
        #expect(result.map(\.id) == ["7", "7"])
        #expect(result.first?.retry == 2.5)
        #expect(result.last?.retry == nil)
    }

    @Test func unknownFieldsAreIgnored() {
        #expect(messages("foo: bar\ndata: x\n\n").first?.data == "x")
    }

    @Test func incompleteMessageIsHeldBack() {
        #expect(messages("data: partial\n").isEmpty)
    }

    @Test(arguments: ["\n", "\r\n", "\r"])
    func lineEndings(ending: String) {
        let raw = ["event: e", "data: 1", "", "data: 2", "", ""].joined(separator: ending)
        #expect(messages(raw).map(\.data) == ["1", "2"])
    }

    @Test func crlfSplitAcrossChunksIsOneLineEnd() {
        var lines = LineSplitter()
        var all = lines.feed(Array("data: a\r".utf8))
        all += lines.feed(Array("\n\r\n".utf8))
        #expect(all == ["data: a", ""])
    }

    @Test func multibyteCharactersSurvive() {
        #expect(messages("data: Grüße ✓\n\n").first?.data == "Grüße ✓")
    }

    @Test func realisticStreamDecodesToEvents() throws {
        let raw = """
        : connected

        event: device.updated
        data: \(Fixtures.deviceEvent.replacingOccurrences(of: "\n", with: ""))

        event: job.updated
        data: \(Fixtures.jobEvent.replacingOccurrences(of: "\n", with: ""))


        """
        let decoder = JSONDecoder.pcn()
        let events = try messages(raw).map { try decoder.decode(Event.self, from: Data($0.data.utf8)) }
        #expect(events.map(\.kind) == [.deviceUpdated, .jobUpdated])
    }
}
