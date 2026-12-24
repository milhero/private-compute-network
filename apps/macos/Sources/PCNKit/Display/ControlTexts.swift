import Foundation

/// The words of the page "Now", of assigning a job and of the exception a device computes through.
extension Texts {
    // MARK: Now

    /// In place of the list of devices: that there are none, or what is missing to know them.
    public func noDevices(_ state: NetworkState) -> String {
        switch state.connection {
        case .starting: self[.subtitleConnecting]
        case .connected: self[state.hubReachable ? .noDevices : .devicesWithoutHub]
        case .notConfigured, .agentUnreachable, .unauthorized, .agentError: self[.devicesWithoutAgent]
        }
    }

    /// The one sentence at the top: what is wrong, or that nothing is.
    public func headline(_ now: NowModel, _ state: NetworkState) -> String {
        guard state.hubReachable else { return headerTitle(state) }
        return switch now.situation {
        case .failed: counted(now.failures.count, one: .nowOneFailed, many: .nowFailed)
        case .stuck: counted(now.stuck, one: .nowOneStuck, many: .nowStuck)
        case .fine: self[.nowFine]
        }
    }

    /// "3 jobs compute, 2 wait. 9 done today."
    public func summary(_ now: NowModel, _ state: NetworkState) -> String {
        guard state.hubReachable else { return headerSubtitle(state) }
        let running = counted(now.running, one: .nowOneRuns, many: .nowRun)
        let text = switch (now.running, now.waiting) {
        case (0, 0): self[.nowNothingRuns]
        case (0, _): counted(now.waiting, one: .nowOneJobWaits, many: .nowJobsWait)
        case (_, 0): running + "."
        default: running + ", " + counted(now.waiting, one: .nowOneWaits, many: .nowWait)
        }
        guard let done = now.doneToday, done > 0 else { return text }
        return text + " " + format(.nowDoneToday, count(done))
    }

    /// "Failed on pc · 5 min ago · exit code 1".
    public func failureDetail(_ job: Job, now: Date) -> String {
        var parts = [job.device.map { format(.jobOnDevice, stateName(job.state), $0) } ?? stateName(job.state)]
        if let finished = job.finished { parts.append(ago(finished, now: now)) }
        if job.state == .failed, let code = job.exitCode { parts.append(exitText(code)) }
        return parts.joined(separator: Self.separator)
    }

    /// What an exit code says: 137 is a program stopped by force, as happens when memory runs out.
    func exitText(_ code: Int) -> String { code == 137 ? self[.exitMemory] : format(.exitCode, String(code)) }

    /// "done by 14:53", with the date when that is another day; nil when nobody can tell.
    public func doneBy(_ finish: Date?, now: Date) -> String? {
        finish.map { format(.doneBy, finishedAt($0, now: now)) }
    }

    /// When a running job will be done; nil without a forecast or once it takes longer. What it takes
    /// longer than usual stands behind it, as with a train: "done by 14:53 (+4 min)"; where that has no
    /// room, `withDelay` leaves it out.
    public func doneBy(_ running: RunningJob, now: Date, withDelay: Bool = true) -> String? {
        guard let left = running.remaining else { return nil }
        guard withDelay, let delay = delay(running.job.ownEstimate) else { return doneBy(now + left, now: now) }
        return format(.doneByLater, finishedAt(now + left, now: now), length(delay))
    }

    /// Why a waiting job has not started. When no device fits it, that comes first, with the reason
    /// once if it is the same everywhere, else per device.
    public func queueReason(_ queued: QueuedJob) -> String {
        let job = queued.job
        guard queued.stuck else { return waitsFor(job) ?? waitingReason(job) ?? stateName(job.state) }
        let bound = job.placement?.device
        let reasons = job.estimates
            .filter { ($0.reason != nil || $0.reasonCode != nil) && (bound == nil || $0.device == bound) }
            .map { (device: $0.device, text: reason($0.reasonCode, fallback: $0.reason)) }
        let why = switch Set(reasons.map(\.text)).count {
        case 0: waitingReason(job)
        case 1: reasons.first?.text
        default: reasons.map { $0.device + ": " + $0.text }.joined(separator: ", ")
        }
        return why.map { format(.stuckBecause, $0) } ?? self[.stuckNoReason]
    }

    // MARK: Assigning

    /// "by hand: vps · put first"; nil when the hub decides alone.
    public func placementNote(_ job: Job) -> String? {
        guard let placement = job.placement else { return nil }
        let parts = [placement.device.map { format(.placedByHand, $0) }, placement.first ? self[.placedFirst] : nil]
            .compactMap(\.self)
        return parts.isEmpty ? nil : parts.joined(separator: Self.separator)
    }

    /// What the hub would do by itself: "currently mac, done in 5 min".
    public func automaticDetail(_ model: AssignModel) -> String {
        guard let best = model.best, let finish = best.finish else { return self[.assignAutomaticNone] }
        return format(.assignAutomaticDetail, best.device, minutesUp(finish))
    }

    /// "free in 3 min · done in 5 min", or what keeps the job off the device.
    public func assignDetail(_ option: AssignOption, _ state: NetworkState, now: Date) -> String {
        guard let estimate = option.estimate, estimate.reasonCode?.code != "pinned_elsewhere" else {
            return state.devices.first { $0.name == option.device }.map { deviceStatus($0, jobs: state.jobs, now: now) } ?? ""
        }
        let first: String
        switch option.kind {
        case .blocked, .impossible: return reason(estimate.reasonCode, fallback: estimate.reason)
        case .asleep: first = self[.assignAsleep]
        case .free: first = self[.assignFree]
        case .busy:
            let wait = estimate.wait ?? 0
            first = wait > 0 ? format(.assignFreeIn, minutesUp(wait)) : self[.assignBusy]
        }
        return estimate.finish.map { first + Self.separator + format(.assignDoneIn, minutesUp($0)) } ?? first
    }

    /// What the button does with the chosen device; nil stands for "automatic".
    public func assignButton(_ option: AssignOption?, force: Bool) -> String {
        guard let option else { return self[.assignLetHub] }
        return switch option.kind {
        case .asleep: format(.assignWake, option.device)
        case .free: format(.assignStart, option.device)
        case .busy, .blocked, .impossible: format(force && option.canForce ? .assignAnyway : .assignReserve, option.device)
        }
    }

    /// What the choice costs, before it is made; nil when there is nothing to say.
    public func assignHint(_ option: AssignOption?, best: DeviceEstimate?, force: Bool, _ state: NetworkState, now: Date) -> String? {
        guard let option else { return nil }
        let forced = force && option.canForce
        if option.estimate?.reasonCode?.code == "too_slow" { return format(.assignTooSlow, option.device) }
        if option.kind == .busy && forced { return format(.assignSlowsOthers, option.device) }
        if option.kind == .blocked {
            return format(forced ? .assignStartsAnyway : .assignWaitsFor, option.device, assignDetail(option, state, now: now))
        }
        guard let later = option.later, let best else { return nil }
        return format(.assignLater, minutesUp(later), best.device)
    }

    // MARK: Computing on until a time

    /// "23:00" or "Tomorrow 7:00".
    public func extensionTimeName(_ time: ExtensionTime) -> String {
        time.tomorrow ? format(.extendTomorrow, timeOfDay(time.until)) : timeOfDay(time.until)
    }

    /// What the exception does and what comes after it.
    public func extendEffect(_ device: Device, now: Date) -> String {
        let then: TextKey = switch device.extended(at: now)?.then ?? device.paused {
        case .afterJob: .extendThenAfterJob
        case .now: .extendThenPaused
        case .off: .extendThenNormal
        }
        return format(.extendMeanwhile, device.name) + " " + format(then, device.name)
    }

    /// "Exception until 1:00, set on mac"; nil without one.
    public func extensionNote(_ device: Device, now: Date) -> String? {
        device.extended(at: now).map { exception in
            exception.by.map { format(.extendedBy, timeOfDay(exception.until), $0) } ?? format(.extended, timeOfDay(exception.until))
        }
    }

    /// "Exception until 1:00", without who set it.
    public func extensionShort(_ device: Device, now: Date) -> String? {
        device.extended(at: now).map { format(.extended, timeOfDay($0.until)) }
    }

    /// The short form beside a device's name: "until 1:00".
    public func extensionMark(_ device: Device, now: Date) -> String? {
        device.extended(at: now).map { format(.extendedShort, timeOfDay($0.until)) }
    }
}
