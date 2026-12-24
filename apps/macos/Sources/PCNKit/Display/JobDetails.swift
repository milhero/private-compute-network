import Foundation

/// What the "Details" of a job show: what it uses, and what other devices would have taken.
public struct JobDetails: Sendable, Hashable {
    /// "2.8 of 4 cores · 3.1 GB of 8 GB"; nil unless the job runs and its agent says so.
    public var usage: String?
    /// The same for what earlier runs needed of what the job asks for; nil while nobody knows.
    public var needs: String?
    /// One line per device, the job's own first; empty when the hub sent none.
    public var comparison: [Line]

    public struct Line: Sendable, Hashable, Identifiable {
        public var device: String
        /// The device the job runs or ran on.
        public var own: Bool
        /// "took 10 min", "expected 12 min", "about 15 min" or "no history".
        public var time: String
        /// What is usual on the job's own device; else why it was left out or not picked, e.g. "Offline".
        /// Nil for nothing to say.
        public var note: String?

        public var id: String { device }
    }
}

extension Texts {
    /// The details of a job, or nil when there is nothing to show and it needs no toggle.
    public func details(_ job: Job, device: Device?) -> JobDetails? {
        let usage = job.state.isActive ? device?.load.jobs[job.id].map(usageText) : nil
        // The order the hub weighed them in, best first; the job's own device leads.
        let own = job.comparison.filter { $0.device == job.device }.prefix(1).map { ownLine(job, $0) }
        let lines = own + job.comparison.filter { $0.device != job.device }.map(otherLine)
        let needs = needsText(job.needs)
        return usage == nil && needs == nil && lines.isEmpty ? nil : JobDetails(usage: usage, needs: needs, comparison: lines)
    }

    private func usageText(_ used: JobUsage) -> String {
        func cores(_ value: Double, _ digits: ClosedRange<Int>) -> String {
            value.formatted(.number.locale(locale).precision(.fractionLength(digits)))
        }
        let cpu = used.cpuLimit > 0
            ? format(.ofCores, cores(used.cpus, 1...1), cores(used.cpuLimit, 0...1))
            : format(.detailsCores, cores(used.cpus, 1...1))
        let memory = used.memoryLimit.bytes > 0
            ? format(.ofMemory, bytes(used.memory), bytes(used.memoryLimit))
            : bytes(used.memory)
        return cpu + Self.separator + memory
    }

    private func ownLine(_ job: Job, _ assigned: DeviceEstimate) -> JobDetails.Line {
        let time = if job.state.isTerminal, let took = job.runTime ?? job.finished.flatMap({ job.elapsed(at: $0) }) {
            format(.detailsTook, length(took))
        } else if let forecast = job.forecast, forecast > 0 {
            format(.detailsExpected, length(forecast))
        } else {
            self[.detailsNoHistory]
        }
        return .init(device: job.device ?? "", own: true, time: time, note: runNote(assigned))
    }

    private func otherLine(_ estimate: DeviceEstimate) -> JobDetails.Line {
        // Without earlier runs the hub works with a default per kind of job, which says nothing here.
        let time = if let run = estimate.run, run > 0, estimate.basisCode?.code != "no_history" {
            format(.detailsAbout, length(run))
        } else {
            self[.detailsNoHistory]
        }
        let note: String? = if !estimate.eligible, estimate.reason != nil || estimate.reasonCode != nil {
            reason(estimate.reasonCode, fallback: estimate.reason)
        } else if estimate.wake != nil {
            self[.detailsAsleep]
        } else if estimate.busy {
            self[.detailsBusy]
        } else {
            nil
        }
        return .init(device: estimate.device, own: false, time: time, note: note)
    }
}
