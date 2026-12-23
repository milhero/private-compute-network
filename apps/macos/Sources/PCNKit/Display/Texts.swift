import Foundation

/// Every sentence and number the window, the menu bar and the notifications show, decided here so
/// it can be tested. The words come from `Strings`; numbers, dates and times follow `locale`.
/// A port of the Windows app's `Texts`, with the same keys and rules.
public struct Texts: Sendable {
    public static let separator = " · "

    public let strings: any Strings
    public let locale: Locale
    public let timeZone: TimeZone

    public init(strings: any Strings, locale: Locale = .current, timeZone: TimeZone = .current) {
        self.strings = strings
        self.locale = locale
        self.timeZone = timeZone
    }

    /// Texts in the chosen language, with dates and numbers from that language or from the Mac.
    public static func make(language: AppLanguage, formats: FormatSource, systemLocale: Locale = .current,
                            timeZone: TimeZone = .current, catalog: URL) throws -> Texts {
        let code = language.code(systemLocale: systemLocale)
        let locale: Locale = switch (formats, language) {
        case (.system, _), (.language, .system): systemLocale
        case (.language, .de): Locale(identifier: "de_DE")
        case (.language, .en): Locale(identifier: "en_US")
        }
        return Texts(strings: try CatalogStrings(catalog: catalog, language: code), locale: locale, timeZone: timeZone)
    }

    /// The plain text for a key.
    public subscript(_ key: TextKey) -> String { strings.text(key) }

    /// The text for a key with `{0}`, `{1}` … filled in.
    public func format(_ key: TextKey, _ args: String...) -> String { Self.fill(self[key], args) }

    static func fill(_ text: String, _ args: [String]) -> String {
        var out = ""
        var rest = Substring(text)
        while let open = rest.firstIndex(of: "{") {
            out += rest[..<open]
            let after = rest[rest.index(after: open)...]
            if let close = after.firstIndex(of: "}"), let index = Int(after[..<close]), args.indices.contains(index) {
                out += args[index]
                rest = after[after.index(after: close)...]
            } else {
                out += "{"
                rest = after
            }
        }
        return out + rest
    }

    /// Fills `{name}` placeholders; a placeholder without a value stays as it is.
    private func named(_ text: String, _ args: [String: String]) -> String {
        text.replacing(#/\{([a-z_]+)\}/#) { match in args[String(match.output.1)] ?? String(match.output.0) }
    }

    // MARK: Header

    public func headerTitle(connection: ConnectionState, state: MenuBarState) -> String {
        switch connection {
        case .starting: return self[.headerConnecting]
        case .notConfigured(.sendsOnly): return self[.headerSendsOnly]
        case .notConfigured: return self[.headerNoAgent]
        case .agentUnreachable: return self[.headerAgentNotRunning]
        case .unauthorized: return self[.headerAccessDenied]
        case .agentError: return self[.headerAgentError]
        case .connected: break
        }
        switch state {
        case .computing: return self[.headerComputing]
        case .paused: return self[.headerPaused]
        case .blocked: return self[.headerBlocked]
        case .hubUnreachable: return self[.headerHubUnreachable]
        case .agentNotRunning: return self[.headerAgentNotRunning]
        case .idle: return self[.headerReady]
        }
    }

    public func headerSubtitle(connection: ConnectionState, state: MenuBarState, thisMac: LocalStatus?, lastHubUpdate: Date?) -> String {
        switch connection {
        case .starting: return self[.subtitleConnecting]
        case .notConfigured(.ready): return self[.subtitleNotJoined]
        case .notConfigured(.moveFirst): return self[.subtitleMoveFirst]
        case .notConfigured(.sendsOnly): return self[.subtitleSendsOnly]
        case .notConfigured: return self[.subtitleNoAgent]
        case .agentUnreachable: return self[.subtitleAgentNotRunning]
        case .unauthorized: return self[.subtitleAccessDenied]
        case .agentError: return self[.subtitleAgentError]
        case .connected: break
        }
        switch state {
        case .computing:
            let jobs = thisMac?.running ?? []
            guard let first = jobs.first else { return self[.subtitleComputing] }
            let name = Self.jobName(first)
            if thisMac?.paused == .afterJob { return format(.subtitlePausesAfter, name) }
            return withMore(name, jobs.count - 1)
        case .paused:
            return self[.subtitlePaused]
        case .blocked:
            return reason(thisMac?.blockedReason, fallback: thisMac?.blocked)
        case .hubUnreachable:
            if let lastHubUpdate { return format(.subtitleLastKnown, timeOfDay(lastHubUpdate)) }
            return self[.subtitleJobsContinue]
        case .agentNotRunning:
            return self[.subtitleAgentNotRunning]
        case .idle:
            return self[.subtitleReady]
        }
    }

    // MARK: Devices

    public func devicesSummary(_ devices: [Device]) -> String {
        format(.devicesOnline, String(devices.filter(\.online).count), String(devices.count))
    }

    /// What a device is doing, with its running jobs already looked up.
    public func deviceStatus(_ device: Device, jobs: [Job], now: Date) -> String {
        switch DeviceActivity(device) {
        case .computing:
            // `jobs` may be every job of the network: the device's own are the ones it runs.
            guard let job = device.running.lazy.compactMap({ id in jobs.first { $0.id == id } }).first
            else { return self[.deviceComputing] }
            return withMore(Self.jobName(job), device.running.count - 1)
        case .paused:
            return self[.devicePaused]
        case .blocked:
            return reason(device.blockedReason, fallback: device.blocked)
        case .offline:
            if let seen = device.lastSeen { return format(.deviceOfflineSince, ago(seen, now: now)) }
            return self[.deviceOffline]
        case .idle:
            return self[.deviceReady]
        }
    }

    /// The device's busiest part: "CPU 24 %" or "GPU 100 %".
    public func loadLabel(_ load: Device.Load) -> String {
        format(load.busiest.isGPU ? .gpu : .cpu, percent(load.busiest.percent))
    }

    /// Both parts, for the pointer: "CPU 24 % · GPU 100 %".
    public func loadDetail(_ load: Device.Load) -> String {
        [format(.cpu, percent(load.cpuPercent)), load.gpuPercent.map { format(.gpu, percent($0)) }]
            .compactMap(\.self).joined(separator: Self.separator)
    }

    // MARK: Jobs

    /// The job's label, or its ID when it has no name.
    public static func jobTitle(_ job: Job) -> String { job.spec.label.isEmpty ? job.id : job.spec.label }

    /// "build · web": the job and its project.
    public static func jobName(_ job: Job) -> String {
        job.spec.project.isEmpty ? jobTitle(job) : jobTitle(job) + separator + job.spec.project
    }

    public func runningJobLocation(_ job: Job) -> String {
        switch (job.spec.project.isEmpty, job.device) {
        case (false, let device?): return format(.jobOnDevice, job.spec.project, device)
        case (true, let device?): return device
        default: return job.spec.project
        }
    }

    /// The running clock ("3:09"), or "Preparing" before the job started.
    public func runningJobClock(_ job: Job, now: Date) -> String {
        job.elapsed(at: now).map(Self.clock) ?? self[.preparing]
    }

    /// "about 4 min left" within the forecast, "longer than expected" past it, else the time limit.
    public func runningJobDetail(_ job: Job, now: Date) -> String? {
        if let remaining = job.remaining(at: now) {
            return remaining > 0 ? format(.aboutLeft, length(remaining)) : self[.longerThanExpected]
        }
        if let timeout = job.spec.timeout { return format(.limit, length(timeout)) }
        return nil
    }

    /// When an open job would be done on each device, best first:
    /// "pc 18 min (waits 9 min) · mac 25 min (wakes up) · not on vps". A running job lists only the
    /// other devices: "elsewhere: mac 14 min · not on vps". Nil when there is nothing to say.
    public func jobEstimates(_ job: Job) -> String? {
        let shown = Self.estimatesToShow(job)
        var parts = shown.filter(\.eligible).map(estimateText)
        let notOn = shown.filter { !$0.eligible }.map(\.device)
        if !notOn.isEmpty { parts.append(format(.estimateNotOn, notOn.joined(separator: ", "))) }
        if parts.isEmpty { return nil }
        let text = parts.joined(separator: Self.separator)
        return job.state.isActive ? format(.estimateElsewhere, text) : text
    }

    /// Why the devices after "not on" cannot take the job, one per line: "vps: No GPU".
    public func jobEstimateReasons(_ job: Job) -> String? {
        let lines = Self.estimatesToShow(job)
            .filter { !$0.eligible && ($0.reason != nil || $0.reasonCode != nil) }
            .map { $0.device + ": " + reason($0.reasonCode, fallback: $0.reason) }
        return lines.isEmpty ? nil : lines.joined(separator: "\n")
    }

    /// All devices for a waiting job; for a running one only those it does not run on.
    private static func estimatesToShow(_ job: Job) -> [DeviceEstimate] {
        if job.state == .queued { return job.estimates }
        if job.state.isActive { return job.estimates.filter { $0.device != job.device } }
        return []
    }

    private func estimateText(_ estimate: DeviceEstimate) -> String {
        let text = estimate.finish.map { estimate.device + " " + minutesUp($0) } ?? estimate.device
        if estimate.wake != nil { return format(.estimateWakesUp, text) }
        if estimate.busy, let wait = estimate.wait { return format(.estimateWaits, text, minutesUp(wait)) }
        return text
    }

    /// Why a waiting job has no device yet; nil when the hub gave no reason.
    public func waitingReason(_ job: Job) -> String? {
        if job.waitingReason == nil && (job.waiting ?? "").trimmingCharacters(in: .whitespaces).isEmpty { return nil }
        return reason(job.waitingReason, fallback: job.waiting)
    }

    /// The device of a job, or "Reused" for one that took an earlier result.
    public func place(_ job: Job) -> String {
        job.device ?? (job.reused == nil ? "–" : self[.reused])
    }

    public func stateName(_ state: JobState) -> String {
        let name = switch state {
        case .queued: "Queued"
        case .assigned: "Assigned"
        case .running: "Running"
        case .succeeded: "Succeeded"
        case .failed: "Failed"
        case .cancelled: "Cancelled"
        case .timedOut: "TimedOut"
        case .lost: "Lost"
        case .unknown: "Unknown"
        }
        return text("State_" + name)
    }

    public func queuedJobDetail(_ job: Job) -> String {
        job.spec.gpu ? format(.needsGpu, job.spec.project) : job.spec.project
    }

    /// How long the job has been waiting, e.g. "waiting 40 sec".
    public func queuedJobWaitLabel(_ job: Job, now: Date) -> String? {
        job.created.map { format(.waiting, span(now.timeIntervalSince($0))) }
    }

    /// The line under a list that was cut short, e.g. "3 more".
    public func moreRows(_ hidden: Int) -> String { hidden == 1 ? self[.oneMore] : format(.more, String(hidden)) }

    private func withMore(_ first: String, _ more: Int) -> String {
        switch more {
        case ...0: return first
        case 1: return format(.andOneMore, first)
        default: return format(.andMore, first, String(more))
        }
    }

    // MARK: Wake

    public func wakeTitle(_ target: Device?) -> String {
        target.map { format(.wakeTitleDevice, $0.name) } ?? self[.wakeTitle]
    }

    // MARK: Settings

    /// "4 of 16 cores".
    public func ofCores(_ value: Int, of cores: Int) -> String { format(.ofCores, String(value), String(cores)) }

    /// "8 GB of 24 GB". The total is rounded up to whole gigabytes: the firmware keeps back a few
    /// hundred megabytes, and the amount people know is the round one.
    public func ofMemory(_ value: ByteCount, of total: ByteCount) -> String {
        let gib: Int64 = 1 << 30
        let whole = total.bytes >= 4 * gib ? (total.bytes + gib - 1) / gib * gib : total.bytes
        return format(.ofMemory, bytes(value), bytes(ByteCount(whole)))
    }

    public func modeName(_ mode: WhileActive) -> String { text("Mode_" + Self.modeKey(mode)) }

    public func modeDetail(_ mode: WhileActive) -> String { text("Mode_" + Self.modeKey(mode) + "_Detail") }

    private static func modeKey(_ mode: WhileActive) -> String { mode.rawValue.prefix(1).uppercased() + mode.rawValue.dropFirst() }

    /// The name of an accent or device colour; the token name if none is known.
    public func colorName(_ color: String) -> String { strings.lookup("Color_" + color) ?? color }

    /// "mac · agent 0.2.0 · cache 3.2 GB of 20 GB".
    public func agentInfo(_ me: LocalStatus) -> String {
        var parts = [me.device]
        if let version = me.agentVersion { parts.append(format(.agentVersion, Self.version(version))) }
        if me.cacheLimit.bytes > 0 { parts.append(format(.cache, bytes(me.cacheUsed), bytes(me.cacheLimit))) }
        return parts.filter { !$0.isEmpty }.joined(separator: Self.separator)
    }

    // MARK: Problems

    /// Why a page could not load or a change did not happen, in words for the person in front of it.
    public func loadProblem(_ error: any Error) -> String {
        guard let error = error as? BackendError else { return self[.loadAgentUnreachable] }
        switch error {
        // The hub's own refusals, passed on by the agent, say what was wrong in their code.
        case .server(_, "not_wakeable"): return self[.loadNotWakeable]
        case .busy, .server(_, "busy"): return self[.loadBusy]
        case .server(_, "forbidden"): return self[.loadForbidden]
        case .server(_, "not_found"): return self[.loadNotFound]
        case .server(_, "conflict"): return self[.loadConflict]
        case .server(_, "name_taken"): return self[.loadNameTaken]
        case .hubUnreachable: return self[.loadHubUnreachable]
        case .agentUnreachable, .notConfigured: return self[.loadAgentUnreachable]
        case .unauthorized: return self[.loadUnauthorized]
        case .unavailable: return self[.loadUnavailable]
        case .invalidResponse: return self[.loadInvalid]
        case .refused: return self[.loadRefused]
        case .server(let status, let code): return format(.loadServer, status > 0 ? String(status) : code ?? "?")
        }
    }

    /// "Not saved: must be from 1 to 10". The agent says per field what it allows; its known
    /// wordings are translated, others are shown as sent, the way reasons are.
    public func settingRefused(_ error: any Error, field: String) -> String {
        if case .refused(let fields, _)? = error as? BackendError, let message = fields[field] {
            return format(.settingRefused, fieldProblem(message))
        }
        return format(.settingRefused, loadProblem(error))
    }

    /// What the agent allows for a field, from its message.
    public func fieldProblem(_ message: String) -> String {
        let text = message.trimmingCharacters(in: .whitespaces)
        if let m = text.wholeMatch(of: #/must be from (\d+) to (\d+)/#) {
            return format(.fieldRange, String(m.output.1), String(m.output.2))
        }
        if let m = text.wholeMatch(of: #/must be at most (.+?), (.+?) less than the (.+?) this device has/#) {
            return format(.fieldAtMost, humanBytes(String(m.output.1)), humanBytes(String(m.output.2)), humanBytes(String(m.output.3)))
        }
        if let m = text.wholeMatch(of: #/must be at least (.+)/#) {
            return format(.fieldAtLeast, humanBytes(String(m.output.1)))
        }
        if let m = text.wholeMatch(of: #/must be one of (.+)/#) {
            return format(.fieldOneOf, String(m.output.1))
        }
        if text == "no GPU found on this device" { return self[.fieldNoGpu] }
        return capitalized(text)
    }

    // MARK: Periods and charts

    /// "+3 vs. yesterday", "−2 vs. last week", "±0 vs. last month".
    public func delta(_ delta: Int, period: Period) -> String {
        let number = String(abs(delta))
        let signed = delta > 0 ? "+" + number : delta < 0 ? "\u{2212}" + number : "\u{00B1}" + number
        return format(period == .today ? .deltaToday : period == .week ? .deltaWeek : .deltaMonth, signed)
    }

    /// The label under a chart bar: the hour ("14"), the weekday ("Mo") or, for a month, the day ("7").
    public func barLabel(_ start: Date, bucket: StatsBucket, month: Bool = false) -> String {
        let parts = calendar.dateComponents([.hour, .day, .weekday], from: start)
        if bucket == .hour { return String(parts.hour ?? 0) }
        if month { return String(parts.day ?? 0) }
        let symbols = calendar.shortWeekdaySymbols
        return symbols[(parts.weekday ?? 1) - 1].trimmingCharacters(in: CharacterSet(charactersIn: "."))
    }

    /// The label under a bar of the given unit.
    public func barLabel(_ start: Date, unit: BarUnit) -> String {
        switch unit {
        case .hour: barLabel(start, bucket: .hour)
        case .weekday: barLabel(start, bucket: .day)
        case .day: barLabel(start, bucket: .day, month: true)
        case .week: start.formatted(style.day().month(.twoDigits))
        case .month: start.formatted(style.month(.abbreviated))
        }
    }

    /// What a bar covers, for the pointer.
    public func barSpan(_ start: Date, unit: BarUnit) -> String {
        switch unit {
        case .hour, .weekday, .day: barLabel(start, unit: unit)
        case .week: format(.statsFrom, day(start))
        case .month: start.formatted(style.month(.wide).year())
        }
    }

    private var style: Date.FormatStyle { Date.FormatStyle(locale: locale, calendar: calendar, timeZone: timeZone) }

    // MARK: A device's page

    public func spanName(_ span: DeviceSpan) -> String {
        switch span {
        case .hour: self[.deviceSpanHour]
        case .day: self[.deviceSpanDay]
        case .week: spanName(StatisticsSpan.sevenDays)
        }
    }

    /// What the device has and how much of it is in use now; nothing while it is away.
    public func deviceFigures(_ device: Device) -> [(title: String, value: String, detail: String)] {
        guard device.online else { return [] }
        let load = device.load
        func details(_ parts: String?...) -> String { parts.compactMap(\.self).joined(separator: Self.separator) }
        func measured(_ sensor: String, _ value: Double?) -> String? { value.map { sensorValue(sensor, $0) } }
        var figures = [(title: self[.deviceProcessor], value: percent(load.cpuPercent),
                        detail: details(load.cores > 0 ? format(.deviceCores, String(load.cores)) : nil,
                                        measured("cpu_temp", load.cpuTemperature)))]
        if let gpu = load.gpuPercent {
            figures.append((self[.deviceGraphics], percent(gpu),
                            details(measured("gpu_temp", load.gpuTemperature), measured("gpu_watts", load.gpuWatts))))
        }
        if load.memory.total > .zero {
            figures.append((self[.deviceMemoryFree], bytes(load.memory.free), details(format(.deviceOf, bytes(load.memory.total)))))
        }
        if load.diskFree > .zero {
            figures.append((self[.deviceDiskFree], bytes(load.diskFree),
                            details(load.cacheUsed > .zero ? format(.deviceCache, bytes(load.cacheUsed)) : nil)))
        }
        return figures
    }

    /// What jobs may use of the device, one title and value per row.
    public func deviceLimits(_ device: Device) -> [(title: String, value: String)] {
        let limits = device.limits
        let cores = number(limits.cpus)
        return [
            (self[.deviceLimitCores], device.load.cores > 0 ? format(.deviceOfTotal, cores, String(device.load.cores)) : cores),
            (self[.deviceMemory], bytes(limits.memory)),
            (self[.deviceGraphics], self[limits.gpu ? .deviceYes : .deviceNo]),
            (self[.deviceLimitJobs], jobCount(limits.maxJobs)),
            (self[.navProjects], device.projects.isEmpty ? self[.deviceAllProjects] : device.projects.joined(separator: ", ")),
        ]
    }

    /// What the hub found out about how long jobs take on the device, the strongest first.
    public func deviceSlows(_ device: Device, _ measured: DeviceMeasurements) -> [String] {
        var lines: [String] = []
        // These lines wrap; a number stays together with its unit.
        func whole(_ value: String) -> String { value.replacing(" ", with: "\u{a0}") }
        // A device that takes one job at a time never has two side by side.
        if device.limits.maxJobs != 1, measured.runs > 0, measured.slowdown >= 0.05 {
            lines.append(format(.deviceBeside, whole(percent(100 * measured.slowdown))))
        }
        lines += measured.influences.filter { abs($0.effect) >= 0.01 }.sorted { abs($0.effect) > abs($1.effect) }.prefix(3).map {
            format($0.effect > 0 ? .deviceLonger : .deviceShorter, sensorName($0.sensor),
                   whole(sensorValue($0.sensor, $0.mean + $0.spread)), whole(sensorValue($0.sensor, $0.mean)), whole(percent(100 * abs($0.effect))))
        }
        return lines.isEmpty ? [format(.deviceNothingSlows, String(measured.runs))] : lines
    }

    /// A measured value in words; one this version does not know keeps the hub's name.
    public func sensorName(_ sensor: String) -> String {
        strings.lookup("Sensor_" + sensor) ?? sensor.replacing("_", with: " ")
    }

    /// A measured value with the unit its name implies.
    public func sensorValue(_ sensor: String, _ value: Double) -> String {
        let whole = value.rounded(.toNearestOrAwayFromZero).formatted(.number.precision(.fractionLength(0)).locale(locale))
        if sensor.hasSuffix("_percent") { return percent(value) }
        if sensor.hasSuffix("_temp") { return format(.deviceCelsius, whole) }
        if sensor.hasSuffix("_mhz") { return format(.deviceMegahertz, whole) }
        if sensor.hasSuffix("_watts") { return format(.deviceWatts, whole) }
        switch sensor {
        case "disk_read", "disk_write", "net_in", "net_out", "swap_io": return format(.devicePerSecond, bytes(ByteCount(Int64(value))))
        case "mem_free", "mem_cached", "host_mem_free", "swap_used", "disk_free", "gpu_mem_used": return bytes(ByteCount(Int64(value)))
        default: return number(value)
        }
    }

    private func number(_ value: Double) -> String {
        value.formatted(.number.precision(.fractionLength(0...1)).locale(locale))
    }

    /// The name of a curve in the legend.
    public func curveName(_ sensor: String) -> String {
        sensor == DevicePage.memory ? self[.deviceMemory] : sensor.hasPrefix("gpu") ? "GPU" : "CPU"
    }

    public func curveTick(_ span: DeviceSpan, _ at: Date) -> String {
        span == .week ? barLabel(at, unit: .weekday) : timeOfDay(at)
    }

    /// One step of the curves, for the pointer: "14:20: CPU 24 % · GPU 100 %". Nil where nothing was measured.
    public func curveTip(_ curves: DeviceCurves, _ lines: [Curve], step: Int) -> String? {
        let parts = lines.compactMap { line in
            line.points[step].map { curveName(line.sensor) + " " + (line.sensor == DevicePage.memory ? percent($0) : sensorValue(line.sensor, $0)) }
        }
        guard !parts.isEmpty else { return nil }
        let at = curves.time(step)
        return (curves.span == .week ? barLabel(at, unit: .weekday) + " " : "") + timeOfDay(at) + ": " + parts.joined(separator: Self.separator)
    }

    // MARK: Statistics

    public func spanName(_ span: StatisticsSpan) -> String {
        switch span {
        case .today: self[.periodToday]
        case .all: self[.spanAll]
        default: format(.spanDays, String(span.days ?? 0))
        }
    }

    public func jobCount(_ count: Int) -> String {
        count == 1 ? self[.statsOneJob] : format(.statsJobCount, count.formatted(.number.locale(locale)))
    }

    /// "Compute time today", "… in the last 7 days" or "… since 17.12.2026".
    public func statisticsTitle(_ model: StatisticsModel) -> String {
        switch model.span {
        case .today: return self[.chartToday]
        case .all: return model.since.map { format(.statsChartSince, day($0)) } ?? self[.kpiComputed]
        default: return format(.statsChartDays, String(model.days))
        }
    }

    /// The day, or today the hour, that computed most; nil while nothing has.
    public func busiest(_ model: StatisticsModel) -> String? {
        model.busiest.map { bar in
            model.span == .today
                ? format(.statsBusiestHour, timeOfDay(bar.start), length(bar.total))
                : format(.statsBusiestDay, day(bar.start), length(bar.total))
        }
    }

    /// "12.5 per active day"; today, on how many of the devices.
    public func jobsDetail(_ model: StatisticsModel) -> String {
        if model.jobs == 0 { return self[.kpiNoJobs] }
        if model.span == .today {
            return format(.statsDevicesUsed, String(model.devices.count { $0.jobs > 0 }), String(model.devices.count))
        }
        let average = Double(model.jobs) / Double(max(1, model.activeDays))
        return format(.statsPerActiveDay, average.formatted(.number.locale(locale).precision(.fractionLength(0...1))))
    }

    /// "on 5 of 7 days"; "not used" without a job; nothing for a single day.
    public func usageDetail(_ usage: Usage, _ model: StatisticsModel) -> String {
        if usage.jobs == 0 { return self[.statsUnused] }
        return model.days > 1 ? format(.statsActiveDays, String(usage.activeDays), String(model.days)) : ""
    }

    // MARK: Notifications

    public func notification(for job: Job, now: Date) -> (title: String, body: String) {
        let key: TextKey = switch job.state {
        case .succeeded: .notifyFinished
        case .timedOut: .notifyTimedOut
        case .lost: .notifyLost
        default: .notifyFailed
        }
        var details = [job.spec.project]
        if job.device != nil || job.reused != nil { details.append(place(job)) }
        if let elapsed = job.elapsed(at: now) { details.append(Self.clock(elapsed)) }
        if job.state == .failed, let code = job.exitCode { details.append(format(.exitCode, String(code))) }
        return (format(key, Self.jobTitle(job)), details.filter { !$0.isEmpty }.joined(separator: Self.separator))
    }

    // MARK: Reasons

    /// The agent reports why a device takes no jobs in plain English ("gaming", "on battery",
    /// "GPU busy (85 %)", "train.py running"). Known ones are translated; others are shown as sent.
    public func reason(_ text: String?) -> String {
        let text = (text ?? "").trimmingCharacters(in: .whitespaces)
        switch text {
        case "gaming": return self[.reasonGaming]
        case "on battery": return self[.reasonOnBattery]
        default: break
        }
        if let m = text.wholeMatch(of: #/GPU busy \((\d{1,3}) ?%\)/#) { return format(.reasonGpuBusy, String(m.output.1)) }
        if let m = text.wholeMatch(of: #/(.+) running/#) { return format(.reasonProgramRunning, String(m.output.1)) }
        return capitalized(text)
    }

    /// A reason the hub sent as a code, in the app's language. A code this version does not know
    /// shows the hub's text instead.
    public func reason(_ reason: Reason?, fallback: String?) -> String {
        guard let reason else { return self.reason(fallback) }
        let args = reason.args
        var text: String?
        switch reason.code {
        case "other":
            text = self.reason(args["text"] ?? fallback)
        case "process", "gpu_busy", "cpu_busy", "runtime_down", "no_history":
            text = named(self.text("Code_" + reason.code), args)
        case "disk_low":
            text = named(self[.codeDiskLow], ["free": humanBytes(args["free"]), "need": humanBytes(args["need"])])
        case "runs_here", "runs_elsewhere":
            text = named(self.text(args["runs"] == "1" ? "Code_\(reason.code)_one" : "Code_" + reason.code), args)
        default:
            text = strings.lookup("Code_" + reason.code)
        }
        guard var text else { return self.reason(fallback ?? reason.code) }
        if ["runs_here", "runs_elsewhere", "no_history"].contains(reason.code), let busy = args["busy_percent"] {
            text = named(self[.codeBusyPercent], ["text": text, "percent": busy])
        }
        return text
    }

    /// A size the hub wrote as "4.0 GiB" in this app's units and number format; others stay as sent.
    private func humanBytes(_ text: String?) -> String {
        guard let text else { return "" }
        guard let m = text.wholeMatch(of: #/(\d+(?:\.\d+)?) (GiB|MiB|B)/#), let value = Double(m.output.1) else { return text }
        let scale: Double = switch m.output.2 { case "GiB": 1_073_741_824; case "MiB": 1_048_576; default: 1 }
        return bytes(ByteCount(Int64(value * scale)))
    }

    // MARK: Numbers, durations and times

    /// A running clock: "4:12" or "1:04:12".
    public static func clock(_ seconds: TimeInterval) -> String {
        let total = Int(max(0, seconds.rounded(.down)))
        let (h, m, s) = (total / 3600, total / 60 % 60, total % 60)
        let two = { (n: Int) in n < 10 ? "0\(n)" : "\(n)" }
        return h > 0 ? "\(h):\(two(m)):\(two(s))" : "\(m):\(two(s))"
    }

    /// A length such as a time limit: "45 sec", "30 min", "2 hr" or "1 hr 30 min".
    public func length(_ seconds: TimeInterval) -> String {
        if seconds < 60 { return format(.durationSeconds, String(Int(max(0, seconds.rounded(.down))))) }
        return minutes(Int((seconds / 60).rounded(.toNearestOrAwayFromZero)))
    }

    /// An estimate in whole minutes, rounded up and at least 1: "1 min", "18 min", "1 hr 20 min".
    public func minutesUp(_ seconds: TimeInterval) -> String { minutes(max(1, Int((seconds / 60).rounded(.up)))) }

    private func minutes(_ minutes: Int) -> String {
        let (h, m) = (minutes / 60, minutes % 60)
        if h == 0 { return format(.durationMinutes, String(m)) }
        return m == 0 ? format(.durationHours, String(h)) : format(.durationHoursMinutes, String(h), String(m))
    }

    /// A short, rough span in its largest unit: "45 sec", "2 min", "3 hr".
    public func span(_ seconds: TimeInterval) -> String {
        let seconds = max(0, seconds)
        if seconds < 60 { return format(.durationSeconds, String(Int(seconds))) }
        if seconds < 3600 { return format(.durationMinutes, String(Int(seconds / 60))) }
        return format(.durationHours, String(Int(seconds / 3600)))
    }

    /// "just now", "5 min ago", "2 hr ago", "yesterday", "3 days ago".
    public func ago(_ then: Date, now: Date) -> String {
        let span = now.timeIntervalSince(then)
        if span < 60 { return self[.agoJustNow] }
        if span < 3600 { return format(.agoMinutes, String(Int(span / 60))) }
        if span < 86400 { return format(.agoHours, String(Int(span / 3600))) }
        if span < 2 * 86400 { return self[.agoYesterday] }
        return format(.agoDays, String(Int(span / 86400)))
    }

    public func percent(_ value: Double) -> String {
        format(.percent, String(Int(min(max(value, 0), 999).rounded(.toNearestOrAwayFromZero))))
    }

    /// Binary sizes in the units Finder's memory figures use: "512 MB", "3.2 GB".
    public func bytes(_ count: ByteCount) -> String {
        let units = ["B", "KB", "MB", "GB", "TB"]
        var value = Double(max(0, count.bytes))
        var unit = 0
        while value >= 1024 && unit < units.count - 1 {
            value /= 1024
            unit += 1
        }
        let digits = unit == 0 || value >= 10 ? 0 : 1
        let number = value.formatted(.number.locale(locale).grouping(.never)
            .precision(.fractionLength(0...digits)).rounded(rule: .toNearestOrAwayFromZero))
        return number + " " + units[unit]
    }

    /// The local time of day in the user's format, e.g. "14:32" or "2:32 PM".
    public func timeOfDay(_ date: Date) -> String {
        date.formatted(Date.FormatStyle(date: .omitted, time: .shortened, locale: locale, calendar: calendar, timeZone: timeZone))
    }

    /// A date with the time of day in the user's format, e.g. "18.12.2026, 14:32".
    public func dateAndTime(_ date: Date) -> String {
        date.formatted(Date.FormatStyle(date: .numeric, time: .shortened, locale: locale, calendar: calendar, timeZone: timeZone))
    }

    /// The same for lists: without the year while it is the current one, e.g. "18.12., 14:32".
    public func dateAndTime(_ date: Date, now: Date) -> String {
        guard calendar.isDate(date, equalTo: now, toGranularity: .year) else { return dateAndTime(date) }
        return date.formatted(Date.FormatStyle(locale: locale, calendar: calendar, timeZone: timeZone)
            .day().month(.defaultDigits).hour().minute())
    }

    /// A version as people say it: "0.3.0", and between two versions with the commit that tells
    /// builds apart, "0.3.0 (1a2b3c4)". What is no version, such as a bare commit, stays as it is.
    public static func version(_ version: String) -> String {
        guard let match = version.wholeMatch(of: #/v?(?<number>\d+\.\d+(?:\.\d+)?)(?:-\d+-g(?<commit>[0-9a-f]+))?(?:-(?<dirty>dirty))?/#) else { return version }
        let notes = [match.output.commit, match.output.dirty].compactMap { $0.map(String.init) }
        return String(match.output.number) + (notes.isEmpty ? "" : " (" + notes.joined(separator: ", ") + ")")
    }

    /// "21 to 40 of 147"; "of more than 1,000" while the hub has rows that were not asked for yet.
    public func pageRange(_ page: Int, size: Int, rows: Int, more: Bool) -> String {
        func whole(_ value: Int) -> String { value.formatted(.number.locale(locale)) }
        return format(more ? .pageRangeMore : .pageRange, whole((page - 1) * size + 1), whole(min(page * size, rows)), whole(rows))
    }

    /// Under "No active jobs": the job that finished last, or how to start the first one.
    public func jobsNone(_ jobs: [Job], now: Date) -> String {
        let done = jobs.filter { $0.state.isTerminal && $0.finished != nil }
        guard let last = done.max(by: { $0.finished! < $1.finished! }), let finished = last.finished else { return self[.jobsNoneYet] }
        return format(.jobsLast, Self.jobName(last), ago(finished, now: now))
    }

    /// A line without the detail in brackets at its end, for a place too narrow for both.
    public static func brief(_ text: String) -> String {
        guard text.hasSuffix(")"), let bracket = text.range(of: " (", options: .backwards), bracket.lowerBound > text.startIndex else { return text }
        return String(text[..<bracket.lowerBound])
    }

    /// A date without the time in the user's format, e.g. "18.12.2026".
    public func day(_ date: Date) -> String {
        date.formatted(Date.FormatStyle(date: .numeric, time: .omitted, locale: locale, calendar: calendar, timeZone: timeZone))
    }

    /// When a job ended: the time of day for today, with the date for an earlier day.
    public func finishedAt(_ date: Date, now: Date) -> String {
        calendar.isDate(date, inSameDayAs: now) ? timeOfDay(date) : dateAndTime(date, now: now)
    }

    // MARK: Helpers

    private var calendar: Calendar {
        var calendar = Calendar(identifier: .gregorian)
        calendar.locale = locale
        calendar.timeZone = timeZone
        return calendar
    }

    /// A key that is built from parts, e.g. "State_Running"; its name when the catalog lacks it.
    private func text(_ key: String) -> String { strings.lookup(key) ?? key }

    private func capitalized(_ text: String) -> String {
        text.isEmpty ? text : text.prefix(1).uppercased(with: locale) + text.dropFirst()
    }
}
