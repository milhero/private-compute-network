import Foundation

/// What the window asks of the simulated network: history, statistics, load curves,
/// the device settings of this Mac and job logs.
extension MockWorld {
    // MARK: Seeding

    /// Fifty waiting jobs in all, with long names, each with the reason it waits (busy layout).
    mutating func seedQueue(now: Date) {
        let reasons: [(String, Reason)] = [
            ("all devices are busy", Reason(code: "busy")),
            ("no device fits", Reason(code: "no_device")),
            ("too little memory", Reason(code: "too_little_memory")),
            ("needs a GPU", Reason(code: "no_gpu")),
        ]
        let waiting = jobs.count { $0.state == .queued }
        for n in 0..<max(0, 50 - waiting) {
            var queued = job(
                n % 7 == 0 ? "integration-tests-against-the-staging-database-with-seed-data" : "e2e-\(n)",
                project: n % 3 == 0 ? "infrastructure-automation-and-deployment-tools" : "web",
                kind: "test", timeout: 1800, state: .queued, created: now - Double(50 - n) * 20)
            let (text, code) = reasons[n % reasons.count]
            queued.waiting = text
            queued.waitingReason = code
            add(queued, duration: .random(in: 60...400, using: &rng))
        }
    }

    /// Finished jobs over the last 30 days, a few per day, on the devices that run jobs.
    mutating func seedHistory(now: Date, perDay: ClosedRange<Int>) {
        let runners = devices.filter { $0.version != nil }.map(\.name)
        let projects = layout == .busy
            ? ["example", "web", "channel", "infrastructure-automation-and-deployment-tools"]
            : ["example", "web", "channel"]
        let names = ["api-tests", "lint", "build", "e2e", "render-intro"]
        for day in 0..<30 {
            for _ in 0..<Int.random(in: perDay, using: &rng) {
                let device = runners[Int.random(in: 0..<runners.count, using: &rng)]
                let run = Double.random(in: 40...1500, using: &rng) / (Self.speed[device] ?? 1)
                let finished = now - Double(day) * 86400 - .random(in: 600...86000, using: &rng)
                let started = finished - run
                let roll = Double.random(in: 0..<1, using: &rng)
                let state: JobState = roll < 0.12 ? .failed : roll < 0.15 ? .cancelled : .succeeded
                let name = names[Int.random(in: 0..<names.count, using: &rng)]
                let project = projects[Int.random(in: 0..<projects.count, using: &rng)]
                history.append(job(name, project: project, kind: name == "render-intro" ? "video" : "test",
                                   timeout: 3600, state: state, created: started - .random(in: 5...300, using: &rng),
                                   started: started, finished: finished, on: device))
            }
        }
    }

    // MARK: Queries

    /// Every job the hub knows, newest first, filtered like `GET /v1/jobs`.
    func jobs(matching query: JobQuery) -> [Job] {
        var all = (listedJobs() + history).sorted { ($0.created ?? .distantPast) > ($1.created ?? .distantPast) }
        if let before = query.before, let i = all.firstIndex(where: { $0.id == before }) {
            all = Array(all[(i + 1)...])
        }
        return Array(all.lazy.filter { job in
            (query.state == nil || job.state == query.state)
                && (query.project == nil || job.spec.project == query.project)
                && (query.device == nil || job.device == query.device)
                && (query.since.map { (job.created ?? .distantPast) >= $0 } ?? true)
                && (query.until.map { (job.created ?? .distantFuture) < $0 } ?? true)
        }.prefix(query.limit ?? 100))
    }

    /// Statistics as the hub computes them, from the finished jobs of the simulation.
    func stats(from: Date, to: Date, bucket: StatsBucket, zone: TimeZone, group: StatsGroup) -> Stats {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = zone
        let unit: Calendar.Component = bucket == .hour ? .hour : .day
        let finished = (jobs + history).filter { job in
            guard job.state.isTerminal, let end = job.finished else { return false }
            return end >= from && end < to
        }
        func key(_ job: Job) -> String { group == .device ? job.device ?? "" : job.spec.project }
        func rows(_ jobs: [Job]) -> [StatsRow] {
            Dictionary(grouping: jobs, by: key).map { key, jobs in
                let runs = jobs.compactMap(\.runTime).sorted()
                return StatsRow(
                    key: key, jobs: jobs.count,
                    succeeded: jobs.count { $0.state == .succeeded },
                    failed: jobs.count { $0.state.isFailure },
                    cancelled: jobs.count { $0.state == .cancelled },
                    compute: runs.reduce(0, +),
                    medianRun: runs.isEmpty ? 0 : runs[runs.count / 2])
            }.sorted { $0.key < $1.key }
        }
        var buckets: [StatsSlice] = []
        var start = calendar.dateInterval(of: unit, for: from)?.start ?? from
        while start < to {
            let end = calendar.date(byAdding: unit, value: 1, to: start) ?? to
            buckets.append(StatsSlice(start: start, rows: rows(finished.filter { $0.finished! >= start && $0.finished! < end })))
            start = end
        }
        let baseline = Self.speed[Self.vps] ?? 1
        let elsewhere = finished.filter { $0.state == .succeeded && $0.device != Self.vps && $0.runTime != nil }
        let saved = devices.contains(where: \.isVPS)
            ? SavedTime(baselineTag: "vps", jobs: elsewhere.count, time: elsewhere.reduce(0) { sum, job in
                let run = job.runTime ?? 0
                return sum + run * (Self.speed[job.device ?? ""] ?? 1) / baseline - run
            })
            : nil
        return Stats(from: from, to: to, bucket: bucket, group: group, buckets: buckets, totals: rows(finished), saved: saved)
    }

    /// One point per minute for every device that is online, around its current load.
    func load(minutes: Int, now: Date) -> LoadHistory {
        var curves: [String: [LoadPoint]] = [:]
        let end = Date(timeIntervalSince1970: (now.timeIntervalSince1970 / 60).rounded(.down) * 60)
        for device in devices where device.online {
            let phase = Double(device.name.unicodeScalars.reduce(0) { $0 + Int($1.value) } % 17)
            curves[device.name] = (0..<minutes).map { i in
                let at = end - Double(minutes - 1 - i) * 60
                let wave = sin((Double(i) + phase) / 5) * 12 + sin((Double(i) + phase) / 2.3) * 5
                return LoadPoint(at: at, percent: min(100, max(0, device.load.cpuPercent + wave)))
            }
        }
        return LoadHistory(minutes: minutes, devices: curves)
    }

    /// What a device would have measured: load in waves, a warm graphics card on the desktop PC.
    func measurements(of name: String, hours: Int, now: Date) -> DeviceMeasurements {
        guard let device = device(name) else { return DeviceMeasurements() }
        let step: TimeInterval = hours > 48 ? 3600 : 60
        let end = (now.timeIntervalSince1970 / step).rounded(.down) * step
        let points = (0..<Int(Double(hours) * 3600 / step)).reversed().map { back in
            let at = Date(timeIntervalSince1970: end - Double(back) * step)
            let hour = at.timeIntervalSince1970 / 3600
            let busy = max(0, sin(hour / 3.1) + sin(hour / 1.3) * 0.4)
            var values = [
                "cpu_percent": Measure(samples: 6, mean: min(100, 8 + 70 * busy + 5 * sin(hour * 23))),
                "mem_free": Measure(samples: 6, mean: Double(device.load.memTotal.bytes) * (0.7 - 0.35 * busy)),
            ]
            if device.load.gpuPercent != nil {
                let gpu = max(0, sin(hour / 4.7 + 1)) * 95
                values["gpu_percent"] = Measure(samples: 6, mean: gpu)
                values["gpu_temp"] = Measure(samples: 6, mean: 36 + gpu * 0.35)
            }
            return MeasurePoint(at: at, values: values)
        }
        return DeviceMeasurements(points: points, slowdown: 0.7, influences: [
            Influence(sensor: "swap_used", effect: 0.12, mean: 15 * 0x1p20, spread: 40 * 0x1p20),
            Influence(sensor: "cpu_mhz", effect: -0.04, mean: 3400, spread: 350),
        ], runs: 59)
    }

    // MARK: Changes

    /// Applies a settings change within the bounds the agent enforces.
    mutating func putSettings(_ update: LocalSettingsUpdate, now: Date) throws(BackendError) -> (LocalSettings, [Event]) {
        let hw = localSettings.hardware
        var fields: [String: String] = [:]
        if let mode = update.whileActive, !localSettings.modes.contains(mode) { fields["while_active"] = "not supported here" }
        if let cpus = update.cpus, cpus < 1 || cpus > Double(hw.cpus) { fields["limits.cpus"] = "must be from 1 to \(hw.cpus)" }
        let maxMemory = hw.memory.bytes - (2 << 30)
        if let memory = update.memory, memory.bytes < 1 << 30 || memory.bytes > maxMemory {
            fields["limits.memory"] = "must be from 1.0 GiB to \(maxMemory >> 30) GiB"
        }
        if update.gpu == true, !hw.gpu { fields["limits.gpu"] = "this device has no GPU" }
        if let cache = update.cacheLimit, cache.bytes < 2 << 30 { fields["cache_limit"] = "must be at least 2.0 GiB" }
        guard fields.isEmpty else { throw .refused(fields: fields, message: "settings out of bounds") }

        if let mode = update.whileActive { localSettings.whileActive = mode }
        if let cpus = update.cpus { localSettings.limits.cpus = cpus }
        if let memory = update.memory { localSettings.limits.memory = memory }
        if let gpu = update.gpu { localSettings.limits.gpu = gpu }
        if let cache = update.cacheLimit { localSettings.cacheLimit = cache }
        guard let d = index(of: Self.thisMac) else { return (localSettings, []) }
        devices[d].limits.cpus = localSettings.limits.cpus
        devices[d].limits.memory = localSettings.limits.memory
        devices[d].limits.gpu = localSettings.limits.gpu
        return (localSettings, [Event(kind: .deviceUpdated, at: now, device: devices[d])])
    }

    /// Empties this Mac's cache unless a job runs on it.
    mutating func clearCache() throws(BackendError) -> ByteCount {
        if device(Self.thisMac)?.running.isEmpty == false { throw .busy }
        let freed = localSettings.hardware.cacheUsed
        localSettings.hardware.cacheUsed = .zero
        return freed
    }

    mutating func cancel(_ id: String, now: Date) -> [Event] {
        guard let j = jobs.firstIndex(where: { $0.id == id }), !jobs[j].state.isTerminal else { return [] }
        jobs[j].state = .cancelled
        jobs[j].finished = now
        jobs[j].runTime = jobs[j].started.map { now.timeIntervalSince($0) }
        var events = [Event(kind: .jobUpdated, at: now, job: jobs[j])]
        if let device = jobs[j].device, let d = index(of: device) {
            devices[d].running.removeAll { $0 == id }
            events.append(Event(kind: .deviceUpdated, at: now, device: devices[d]))
        }
        return events
    }

    mutating func setColor(_ color: String, of name: String, now: Date) -> [Event] {
        guard let d = index(of: name) else { return [] }
        devices[d].color = color
        return [Event(kind: .deviceUpdated, at: now, device: devices[d])]
    }

    mutating func setAutoWake(_ enabled: Bool, of name: String, now: Date) -> [Event] {
        guard let d = index(of: name), devices[d].wakeable else { return [] }
        devices[d].autoWake = enabled
        return [Event(kind: .deviceUpdated, at: now, device: devices[d])]
    }

    // MARK: Logs

    /// The log of a job so far: a few lines at the start, one line every three seconds while it
    /// runs, and the exit status once it is done. Nil for a job the world does not know.
    func logText(of id: String, now: Date) -> String? {
        guard let job = (jobs + history).first(where: { $0.id == id }) else { return nil }
        var text = "$ pcn run \(job.spec.label) (\(job.spec.project))\n"
        guard let started = job.started else { return text }
        text += "toolbox \(job.spec.toolbox) ready\n"
        let end = job.finished ?? now
        let steps = Int(max(0, end.timeIntervalSince(started)) / 3)
        for step in 0..<min(steps, 400) {
            text += "[\((started + Double(step) * 3).formatted(.iso8601.time(includingFractionalSeconds: false)))] step \(step + 1) ok\n"
        }
        switch job.state {
        case .succeeded: text += "exit 0\n"
        case .failed, .timedOut, .lost: text += "exit 1\n"
        case .cancelled: text += "cancelled\n"
        default: break
        }
        return text
    }
}
