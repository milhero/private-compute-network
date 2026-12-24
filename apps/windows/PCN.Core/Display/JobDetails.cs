using PCN.Core.Models;
using K = PCN.Core.Display.TextKeys;

namespace PCN.Core.Display;

/// <summary>What the "Details" of a job card show: what it uses, and what other devices would have taken.</summary>
/// <param name="Usage">"2.8 of 4 cores · 3.1 GB of 8 GB"; null unless the job runs and its agent says so.</param>
/// <param name="Needs">The same for what earlier runs needed of what the job asks for; null while nobody knows.</param>
/// <param name="Comparison">One line per device, the job's own first; empty when the hub sent none.</param>
public sealed record JobDetails(string? Usage, string? Needs, IReadOnlyList<ComparisonLine> Comparison);

/// <summary>One device in the comparison.</summary>
/// <param name="Time">"took 10 min", "expected 12 min", "about 15 min" or "no history".</param>
/// <param name="Note">What is usual on the job's own device; else why it was left out or not picked, e.g. "Offline"; null for nothing to say.</param>
public sealed record ComparisonLine(string Device, bool Own, string Time, string? Note);

public sealed partial class Texts
{
    /// <summary>The details of a job, or null when there is nothing to show and the card needs no toggle.</summary>
    public JobDetails? Details(Job job, Device? device)
    {
        var usage = job.State.IsActive() && device is not null && device.Load.Jobs.TryGetValue(job.Id, out var used) ? UsageText(used) : null;
        // The order the hub weighed them in, best first; the job's own device leads.
        var lines = job.Comparison.Where(e => e.Device == job.Device).Select(e => OwnLine(job, e))
            .Concat(job.Comparison.Where(e => e.Device != job.Device).Select(OtherLine))
            .ToList();
        var needs = NeedsText(job.Needs);
        return usage is null && needs is null && lines.Count == 0 ? null : new JobDetails(usage, needs, lines);
    }

    private string UsageText(JobUsage used)
    {
        var cores = used.Cpus.ToString("0.0", Culture);
        return (used.CpuLimit > 0 ? Format(K.OfCores, cores, used.CpuLimit.ToString("0.#", Culture)) : Format(K.DetailsCores, cores))
            + Separator
            + (used.MemoryLimit > 0 ? Format(K.OfMemory, Bytes(used.Memory), Bytes(used.MemoryLimit)) : Bytes(used.Memory));
    }

    private ComparisonLine OwnLine(Job job, DeviceEstimate assigned)
    {
        var time = job.State.IsTerminal() && (job.RunTime ?? (job.Finished is { } end ? job.Elapsed(end) : null)) is { } took ? Format(K.DetailsTook, Length(took))
            : job.Forecast is { } forecast && forecast > TimeSpan.Zero ? Format(K.DetailsExpected, Length(forecast))
            : this[K.DetailsNoHistory];
        return new ComparisonLine(job.Device ?? "", true, time, RunNote(assigned));
    }

    private ComparisonLine OtherLine(DeviceEstimate e)
    {
        // Without earlier runs the hub works with a default per kind of job, which says nothing here.
        var time = e.Run is { } run && run > TimeSpan.Zero && e.BasisCode?.Code != "no_history"
            ? Format(K.DetailsAbout, Length(run))
            : this[K.DetailsNoHistory];
        var note = !e.Eligible && (e.Reason is not null || e.ReasonCode is not null) ? Reason(e.ReasonCode, e.Reason)
            : e.Wake is not null ? this[K.DetailsAsleep]
            : e.Busy ? this[K.DetailsBusy]
            : null;
        return new ComparisonLine(e.Device, false, time, note);
    }
}
