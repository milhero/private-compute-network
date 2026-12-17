import Foundation

/// One dispatched Server-Sent Events message.
public struct SSEMessage: Sendable, Equatable {
    /// The `event:` field; "message" when the server sent none.
    public var event: String = "message"
    /// All `data:` lines of the message, joined with newlines.
    public var data: String = ""
    /// The last `id:` seen, if any. Sent back as `Last-Event-ID` on reconnect.
    public var id: String?
    /// A reconnect delay requested by the server with `retry:`.
    public var retry: TimeInterval?
}

/// Turns the lines of a `text/event-stream` into messages, following the
/// WHATWG rules: an empty line dispatches, lines starting with ":" are
/// comments (often used as keep-alives), and one space after the colon is dropped.
public struct SSEParser: Sendable {
    private var event = ""
    private var dataLines: [String] = []
    private var hasData = false
    private var lastID: String?
    private var retry: TimeInterval?

    public init() {}

    /// Feeds one line without its line terminator. Returns a message when the line completes one.
    public mutating func feed(line: String) -> SSEMessage? {
        if line.isEmpty { return dispatch() }
        if line.hasPrefix(":") { return nil }

        let field: Substring
        var value: Substring
        if let colon = line.firstIndex(of: ":") {
            field = line[..<colon]
            value = line[line.index(after: colon)...]
            if value.hasPrefix(" ") { value = value.dropFirst() }
        } else {
            field = Substring(line)
            value = ""
        }

        switch field {
        case "event": event = String(value)
        case "data":
            dataLines.append(String(value))
            hasData = true
        case "id":
            // An id containing NUL must be ignored per spec.
            if !value.contains("\0") { lastID = String(value) }
        case "retry":
            if let ms = Int(value), ms >= 0 { retry = TimeInterval(ms) / 1000 }
        default: break
        }
        return nil
    }

    private mutating func dispatch() -> SSEMessage? {
        defer {
            event = ""
            dataLines = []
            hasData = false
            retry = nil
        }
        // A block without data lines is not dispatched (it may only have set id or retry).
        guard hasData else { return nil }
        return SSEMessage(
            event: event.isEmpty ? "message" : event,
            data: dataLines.joined(separator: "\n"),
            id: lastID,
            retry: retry
        )
    }
}

/// Splits a byte stream into lines on LF, CRLF or a lone CR, as SSE requires.
/// `URLSession.AsyncBytes.lines` cannot be used because it drops the empty
/// lines that separate SSE messages.
public struct LineSplitter: Sendable {
    private var buffer: [UInt8] = []
    private var lastWasCR = false

    public init() {}

    /// Feeds one byte; returns a completed line when the byte ends one.
    public mutating func feed(_ byte: UInt8) -> String? {
        switch byte {
        case 0x0A: // LF
            if lastWasCR {
                // Second half of CRLF: the line was already emitted at the CR.
                lastWasCR = false
                return nil
            }
            return flush()
        case 0x0D: // CR
            lastWasCR = true
            return flush()
        default:
            lastWasCR = false
            buffer.append(byte)
            return nil
        }
    }

    /// Feeds a chunk of bytes and returns all lines it completes.
    public mutating func feed<S: Sequence>(_ bytes: S) -> [String] where S.Element == UInt8 {
        bytes.compactMap { feed($0) }
    }

    private mutating func flush() -> String {
        defer { buffer.removeAll(keepingCapacity: true) }
        // Splitting only on ASCII CR/LF never cuts a multi-byte UTF-8 character.
        return String(decoding: buffer, as: UTF8.self)
    }
}
