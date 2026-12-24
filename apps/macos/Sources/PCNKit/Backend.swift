import Foundation

/// Where the app gets its data from: the local agent, or the mock network.
/// Methods throw `BackendError` (or `CancellationError` when the task was cancelled).
public protocol Backend: Sendable {
    func status() async throws -> LocalStatus
    func devices() async throws -> [Device]
    func jobs() async throws -> [Job]

    /// Opens the live stream. The stream first yields `.opened` once the
    /// connection stands, then events, and ends or throws when it drops.
    func liveUpdates() -> AsyncThrowingStream<LiveUpdate, any Error>

    /// Pauses or resumes a device. Returns the updated device when the hub sent it back.
    func setPause(device: String, mode: PauseMode) async throws -> Device?

    /// Asks the hub to wake a sleeping device (wake-on-LAN).
    func wake(device: String) async throws

    // MARK: The window

    /// Jobs newest first, filtered and a page at a time.
    func jobs(_ query: JobQuery) async throws -> [Job]
    /// Finished jobs per hour or day between two times; days and hours follow `timeZone` (IANA name).
    func stats(from: Date, to: Date, bucket: StatsBucket, timeZone: String, group: StatsGroup) async throws -> Stats
    /// What a device measured over the last hours; `values` names what the points hold.
    func measurements(device: String, hours: Int, values: [String]) async throws -> DeviceMeasurements
    /// A job's log from a byte offset to its current end.
    func log(job: String, offset: Int64) async throws -> LogChunk
    /// A job's log from a byte offset, followed until the job ends or the stream is cancelled.
    func followLog(job: String, offset: Int64) -> AsyncThrowingStream<String, any Error>
    func cancel(job: String) async throws
    /// Decides by hand where and when a waiting job runs; `Placement.none` leaves it to the hub again.
    /// Throws `BackendError.notPossible` when the job cannot run on that device at all.
    func place(job: String, _ placement: Placement) async throws
    /// Lets a device compute until a time, at most a day ahead, whatever pauses it meanwhile.
    func extend(device: String, until: Date) async throws
    /// Ends that at once; a pause that waited takes effect.
    func endExtension(device: String) async throws
    /// The device settings the agent lets the app change, with this device's bounds.
    func settings() async throws -> LocalSettings
    /// Changes device settings; throws `BackendError.refused` with a message per field it does not accept.
    func putSettings(_ update: LocalSettingsUpdate) async throws -> LocalSettings
    /// Empties the image and toolbox cache; throws `BackendError.busy` while a job runs. Returns the bytes freed.
    func clearCache() async throws -> ByteCount
    /// Starts this device's container runtime.
    func startRuntime() async throws
    func setAutoWake(device: String, enabled: Bool) async throws
    /// Invites one new device; the answer has the code to type on it. Needs the role admin, as do the next four.
    func invite(roles: [String]) async throws -> Invitation
    func invitation(id: String) async throws -> Invitation
    /// Lets the device in that shows this number. Throws `.server` with the code "wrong_number" for another one.
    func confirm(invitation: String, number: String) async throws -> Invitation
    func withdraw(invitation: String) async throws
    /// Takes a device out of the network; its certificate stops working at once.
    func remove(device: String) async throws
    /// Tells the agent whether someone works at this Mac.
    func sendPresence(_ report: PresenceReport) async throws
}

/// Backends written before the window (and test fakes) answer the window's calls as an agent
/// that does not offer them yet.
extension Backend {
    public func jobs(_ query: JobQuery) async throws -> [Job] { throw BackendError.unavailable }
    public func stats(from: Date, to: Date, bucket: StatsBucket, timeZone: String, group: StatsGroup) async throws -> Stats {
        throw BackendError.unavailable
    }
    public func measurements(device: String, hours: Int, values: [String]) async throws -> DeviceMeasurements { throw BackendError.unavailable }
    public func log(job: String, offset: Int64) async throws -> LogChunk { throw BackendError.unavailable }
    public func followLog(job: String, offset: Int64) -> AsyncThrowingStream<String, any Error> {
        AsyncThrowingStream { $0.finish(throwing: BackendError.unavailable) }
    }
    public func cancel(job: String) async throws { throw BackendError.unavailable }
    public func place(job: String, _ placement: Placement) async throws { throw BackendError.unavailable }
    public func extend(device: String, until: Date) async throws { throw BackendError.unavailable }
    public func endExtension(device: String) async throws { throw BackendError.unavailable }
    public func settings() async throws -> LocalSettings { throw BackendError.unavailable }
    public func putSettings(_ update: LocalSettingsUpdate) async throws -> LocalSettings { throw BackendError.unavailable }
    public func clearCache() async throws -> ByteCount { throw BackendError.unavailable }
    public func startRuntime() async throws { throw BackendError.unavailable }
    public func setAutoWake(device: String, enabled: Bool) async throws { throw BackendError.unavailable }
    public func invite(roles: [String]) async throws -> Invitation { throw BackendError.unavailable }
    public func invitation(id: String) async throws -> Invitation { throw BackendError.unavailable }
    public func confirm(invitation: String, number: String) async throws -> Invitation { throw BackendError.unavailable }
    public func withdraw(invitation: String) async throws { throw BackendError.unavailable }
    public func remove(device: String) async throws { throw BackendError.unavailable }
    public func sendPresence(_ report: PresenceReport) async throws { throw BackendError.unavailable }
}

public enum LiveUpdate: Sendable {
    case opened
    case event(Event)
}
