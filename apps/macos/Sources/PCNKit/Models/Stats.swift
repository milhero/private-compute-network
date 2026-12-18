import Foundation

public enum StatsBucket: String, Sendable, Hashable, Decodable {
    case day, hour
}

public enum StatsGroup: String, Sendable, Hashable, Decodable {
    case device, project
}

/// Finished jobs per hour or day and per device or project. Mirrors `api.Stats`.
public struct Stats: Sendable, Hashable {
    public static let empty = Stats()

    public var from: Date?
    public var to: Date?
    public var bucket: StatsBucket = .day
    public var group: StatsGroup = .device
    /// Every bucket of the range in order, empty ones included.
    public var buckets: [StatsSlice] = []
    public var totals: [StatsRow] = []
    /// Time saved against the baseline devices; nil when no device has the baseline tag.
    public var saved: SavedTime?

    public init(from: Date? = nil, to: Date? = nil, bucket: StatsBucket = .day, group: StatsGroup = .device,
                buckets: [StatsSlice] = [], totals: [StatsRow] = [], saved: SavedTime? = nil) {
        self.from = from
        self.to = to
        self.bucket = bucket
        self.group = group
        self.buckets = buckets
        self.totals = totals
        self.saved = saved
    }
}

/// One hour or day, starting at `start`, with a row per device or project.
public struct StatsSlice: Sendable, Hashable, Decodable {
    public var start: Date
    public var rows: [StatsRow]

    public init(start: Date, rows: [StatsRow]) {
        self.start = start
        self.rows = rows
    }

    private enum Keys: String, CodingKey { case start, rows }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: Keys.self)
        start = try c.decode(Date.self, forKey: .start)
        rows = c.lossyList(.rows)
    }
}

public struct StatsRow: Sendable, Hashable, Decodable {
    public var key: String
    public var jobs: Int = 0
    public var succeeded: Int = 0
    /// Failed, timed out and lost jobs.
    public var failed: Int = 0
    public var cancelled: Int = 0
    /// The run phases of all counted jobs together, in seconds.
    public var compute: TimeInterval = 0
    public var medianRun: TimeInterval = 0

    public init(key: String, jobs: Int = 0, succeeded: Int = 0, failed: Int = 0, cancelled: Int = 0,
                compute: TimeInterval = 0, medianRun: TimeInterval = 0) {
        self.key = key
        self.jobs = jobs
        self.succeeded = succeeded
        self.failed = failed
        self.cancelled = cancelled
        self.compute = compute
        self.medianRun = medianRun
    }

    private enum Keys: String, CodingKey {
        case key, jobs, succeeded, failed, cancelled, compute
        case medianRun = "median_run"
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: Keys.self)
        key = try c.decode(String.self, forKey: .key)
        jobs = c.value(.jobs, or: 0)
        succeeded = c.value(.succeeded, or: 0)
        failed = c.value(.failed, or: 0)
        cancelled = c.value(.cancelled, or: 0)
        compute = c.nonEmptyString(.compute).flatMap(GoDuration.parse) ?? 0
        medianRun = c.nonEmptyString(.medianRun).flatMap(GoDuration.parse) ?? 0
    }
}

/// How much shorter succeeded jobs ran than expected on the baseline; negative when slower.
public struct SavedTime: Sendable, Hashable, Decodable {
    public var baselineTag: String
    public var jobs: Int
    public var time: TimeInterval

    public init(baselineTag: String, jobs: Int, time: TimeInterval) {
        self.baselineTag = baselineTag
        self.jobs = jobs
        self.time = time
    }

    private enum Keys: String, CodingKey {
        case jobs, time
        case baselineTag = "baseline_tag"
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: Keys.self)
        baselineTag = c.value(.baselineTag, or: "")
        jobs = c.value(.jobs, or: 0)
        time = c.nonEmptyString(.time).flatMap(GoDuration.parse) ?? 0
    }
}

extension Stats: Decodable {
    private enum Keys: String, CodingKey { case from, to, bucket, group, buckets, totals, saved }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: Keys.self)
        from = c.optional(.from)
        to = c.optional(.to)
        bucket = c.value(.bucket, or: .day)
        group = c.value(.group, or: .device)
        buckets = c.lossyList(.buckets)
        totals = c.lossyList(.totals)
        saved = c.optional(.saved)
    }
}
