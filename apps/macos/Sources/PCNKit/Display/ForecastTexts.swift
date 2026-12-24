import Foundation

/// How long a job takes, what is usual, and why it differs now.
extension Texts {
    /// What a factor must add at least to be named, and a delay to be shown without asking.
    private static let leastFactor: TimeInterval = 15
    private static let leastDelay: TimeInterval = 60

    /// How much longer than usual the job takes on the device now; nil when that is not worth a word.
    func delay(_ estimate: DeviceEstimate?) -> TimeInterval? {
        guard let estimate, let run = estimate.run, let usual = estimate.usual else { return nil }
        let delay = run - usual
        return delay >= Self.leastDelay && delay >= usual / 10 ? delay : nil
    }

    /// "usually 8 min, +4 min from other programs (60 %)"; nil when the hub knows no usual time.
    public func runNote(_ estimate: DeviceEstimate?) -> String? {
        guard let estimate, let usual = estimate.usual, estimate.basisCode?.code != "no_history" else { return nil }
        let factors = estimate.factors
            .filter { abs($0.extra) >= Self.leastFactor && abs($0.extra) >= usual / 20 }
            .map { format($0.extra > 0 ? .runMore : .runLess, length(abs($0.extra)), factorName($0)) }
        return ([format(.runUsual, length(usual))] + factors).joined(separator: ", ")
    }

    private func factorName(_ factor: RunFactor) -> String {
        let one = factor.code == "jobs_beside" && factor.args["jobs"] == "1"
        guard let text = one ? self[.codeJobsBesideOne] : strings.lookup("Code_" + factor.code) else {
            return factor.code.replacing("_", with: " ") // from a newer hub
        }
        var args = factor.args
        args["sensor"] = args["sensor"].map(sensorName)
        return named(text, args)
    }

    /// For the pointer on a running job: the clock and what is left, the latest end, and what is usual.
    public func runningNote(_ job: Job, now: Date) -> String {
        let first = [runningJobClock(job, now: now), runningJobDetail(job, now: now)].compactMap(\.self)
        var lines = [first.joined(separator: Self.separator)]
        if let ends = job.ends, let late = job.endsLate, late > now, late.timeIntervalSince(ends) >= Self.leastDelay {
            lines.append(format(.runLate, finishedAt(late, now: now)))
        }
        if let usual = runNote(job.ownEstimate) { lines.append(usual) }
        return lines.map(capitalized).joined(separator: "\n")
    }

    /// "Waiting for pc, its turn in about 12 min" or "pc: Paused"; nil when the reason names the device itself
    /// or holds for all.
    func waitsFor(_ job: Job) -> String? {
        guard let device = job.waitingDevice, let reason = job.waitingReason, reason.args["device"] == nil else { return nil }
        guard reason.code == "busy" else { return device + ": " + self.reason(reason, fallback: job.waiting) }
        let wait = job.estimates.first { $0.device == device }?.wait ?? 0
        return wait > 0 ? format(.queueWaitsForUntil, device, minutesUp(wait)) : format(.queueWaitsFor, device)
    }

    /// What the device does, and for a full one when it has room again.
    public func deviceStatusWithRoom(_ device: Device, jobs: [Job], now: Date) -> String {
        let status = deviceStatus(device, jobs: jobs, now: now)
        guard let until = device.busyUntil, until > now, !device.running.isEmpty else { return status }
        return status + Self.separator + format(.deviceRoomIn, minutesUp(until.timeIntervalSince(now)))
    }

    /// What to know about a run on the chosen device: what is usual, and where it gets less than it asks for.
    public func assignForecast(_ job: Job, _ estimate: DeviceEstimate?) -> String? {
        guard let estimate, estimate.eligible else { return nil }
        var lines: [String] = []
        if delay(estimate) != nil, let note = runNote(estimate) { lines.append(capitalized(note) + ".") }
        if estimate.memory > .zero { lines.append(format(.assignGetsMemory, bytes(estimate.memory), bytes(job.spec.memory))) }
        if estimate.cpus > 0 { lines.append(format(.assignGetsCores, number(estimate.cpus), number(job.spec.cpus))) }
        return lines.isEmpty ? nil : lines.joined(separator: "\n")
    }

    /// "1.7 of 4 cores · 2.5 GB of 8 GB": what the hub plans with of what the job asks for.
    func needsText(_ needs: Job.Needs?) -> String? {
        guard let needs else { return nil }
        var parts: [String] = []
        if needs.cpus > 0 { parts.append(format(.ofCores, number(needs.cpus), number(needs.asksCPUs))) }
        if needs.memory > .zero { parts.append(format(.ofMemory, bytes(needs.memory), bytes(needs.asksMemory))) }
        return parts.isEmpty ? nil : parts.joined(separator: Self.separator)
    }
}
