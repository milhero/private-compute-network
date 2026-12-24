import Foundation

/// Which jobs `GET /v1/jobs` returns: newest first, filtered, a page at a time.
public struct JobQuery: Sendable, Hashable {
    /// The states to return; none means all of them.
    public var states: [JobState]
    public var project: String?
    public var device: String?
    /// Jobs created at or after this time.
    public var since: Date?
    /// Jobs created before this time.
    public var until: Date?
    /// The last job of the previous page; the page continues after it.
    public var before: String?
    public var limit: Int?

    public init(states: [JobState] = [], project: String? = nil, device: String? = nil, since: Date? = nil,
                until: Date? = nil, before: String? = nil, limit: Int? = nil) {
        self.states = states
        self.project = project
        self.device = device
        self.since = since
        self.until = until
        self.before = before
        self.limit = limit
    }

    public var queryItems: [URLQueryItem] {
        var items: [URLQueryItem] = []
        func add(_ name: String, _ value: String?) {
            if let value, !value.isEmpty { items.append(URLQueryItem(name: name, value: value)) }
        }
        add("state", states.map(\.rawValue).joined(separator: ","))
        add("project", project)
        add("device", device)
        add("since", since.map(RFC3339.utc))
        add("until", until.map(RFC3339.utc))
        add("before", before)
        add("limit", limit.map(String.init))
        return items
    }
}

/// A piece of a job's log and the byte offset to ask for next.
public struct LogChunk: Sendable, Hashable {
    public var text: String
    public var next: Int64

    public init(text: String, next: Int64) {
        self.text = text
        self.next = next
    }
}

extension RFC3339 {
    /// A time in UTC with whole seconds, as the hub's query parameters take it.
    static func utc(_ date: Date) -> String {
        date.formatted(Date.ISO8601FormatStyle(timeZone: .gmt))
    }
}
