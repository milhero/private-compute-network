using PCN.Core.Models;
using K = PCN.Core.Display.TextKeys;

namespace PCN.Core.Display;

/// <summary>How long a job takes, what is usual, and why it differs now.</summary>
public sealed partial class Texts
{
    /// <summary>What a factor must add at least to be named, and a delay to be shown without asking.</summary>
    private static readonly TimeSpan LeastFactor = TimeSpan.FromSeconds(15), LeastDelay = TimeSpan.FromMinutes(1);

    /// <summary>How much longer than usual the job takes on the device now; null when that is not worth a word.</summary>
    private static TimeSpan? Delay(DeviceEstimate? e) =>
        e is { Run: { } run, Usual: { } usual } && run - usual is var delay && delay >= LeastDelay && delay >= usual / 10 ? delay : null;

    /// <summary>"usually 8 min, +4 min from other programs (60 %)"; null when the hub knows no usual time.</summary>
    public string? RunNote(DeviceEstimate? e)
    {
        if (e is not { Usual: { } usual } || usual <= TimeSpan.Zero || e.BasisCode?.Code == "no_history") return null;
        var parts = new List<string> { Format(K.RunUsual, Length(usual)) };
        parts.AddRange(e.Factors.Where(f => f.Extra.Duration() >= LeastFactor && f.Extra.Duration() >= usual / 20)
            .Select(f => Format(f.Extra > TimeSpan.Zero ? K.RunMore : K.RunLess, Length(f.Extra.Duration()), FactorName(f))));
        return string.Join(", ", parts);
    }

    private string FactorName(RunFactor factor)
    {
        var one = factor.Code == "jobs_beside" && factor.Args.GetValueOrDefault("jobs") == "1";
        var key = one ? K.CodeJobsBesideOne : "Code_" + factor.Code;
        if (this[key] == key) return factor.Code.Replace('_', ' '); // from a newer hub
        return Named(key, factor.Args.ToDictionary(a => a.Key, a => a.Key == "sensor" ? SensorName(a.Value) : a.Value));
    }

    /// <summary>For the pointer on a running job: the clock and what is left, the latest end, and what is usual.</summary>
    public string RunningNote(Job job, DateTimeOffset now)
    {
        var clock = RunningJobClock(job, now);
        var lines = new List<string> { RunningJobDetail(job, now) is { } detail ? clock + Separator + detail : clock };
        if (job is { Ends: { } ends, EndsLate: { } late } && late > now && late - ends >= LeastDelay) lines.Add(Format(K.RunLate, FinishedAt(late, now)));
        if (RunNote(job.OwnEstimate) is { } usual) lines.Add(usual);
        return string.Join("\n", lines.Select(l => char.ToUpper(l[0], Culture) + l[1..]));
    }

    /// <summary>"Waits for pc, its turn in about 12 min" or "pc: Paused"; null when the reason names the device itself or holds for all.</summary>
    private string? WaitsFor(Job job)
    {
        if (job.WaitingDevice is not { } device || job.WaitingReason is not { } reason || reason.Args.ContainsKey("device")) return null;
        if (reason.Code != "busy") return device + ": " + Reason(reason, job.Waiting);
        var wait = job.Estimates.FirstOrDefault(e => e.Device == device)?.Wait;
        return wait is { } w && w > TimeSpan.Zero ? Format(K.QueueWaitsForUntil, device, MinutesUp(w)) : Format(K.QueueWaitsFor, device);
    }

    /// <summary>What the device does, and for a full one when it has room again.</summary>
    public string DeviceStatusWithRoom(Device device, State.NetworkState state, DateTimeOffset now)
    {
        var status = DeviceStatus(device, state, now);
        return device.BusyUntil is { } until && until > now && device.Running.Count > 0
            ? status + Separator + Format(K.DeviceRoomIn, MinutesUp(until - now))
            : status;
    }

    /// <summary>What to know about a run on the chosen device: what is usual, and where it gets less than it asks for.</summary>
    public string? AssignForecast(Job job, DeviceEstimate? e)
    {
        if (e is not { Eligible: true }) return null;
        var lines = new List<string>();
        if (Delay(e) is not null && RunNote(e) is { } note) lines.Add(char.ToUpper(note[0], Culture) + note[1..] + ".");
        if (e.Memory > 0) lines.Add(Format(K.AssignGetsMemory, Bytes(e.Memory), Bytes(job.Spec.Memory)));
        if (e.Cpus > 0) lines.Add(Format(K.AssignGetsCores, Cores(e.Cpus), Cores(job.Spec.Cpus)));
        return lines.Count == 0 ? null : string.Join("\n", lines);
    }

    /// <summary>"1.7 of 4 cores · 2.5 GB of 8 GB": what the hub plans with of what the job asks for.</summary>
    private string? NeedsText(JobNeeds? needs)
    {
        if (needs is null) return null;
        var cores = needs.Cpus > 0 ? Format(K.OfCores, Cores(needs.Cpus), Cores(needs.AsksCpus)) : null;
        var memory = needs.Memory > 0 ? Format(K.OfMemory, Bytes(needs.Memory), Bytes(needs.AsksMemory)) : null;
        return string.Join(Separator, new[] { cores, memory }.OfType<string>());
    }

    private string Cores(double value) => value.ToString("0.#", Culture);
}
