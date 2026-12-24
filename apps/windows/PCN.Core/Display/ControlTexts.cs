using PCN.Core.Models;
using PCN.Core.State;
using K = PCN.Core.Display.TextKeys;

namespace PCN.Core.Display;

/// <summary>The words of the page "Now", of assigning a job and of the exception a device computes through.</summary>
public sealed partial class Texts
{
    private string Counted(int count, string one, string many) => count == 1 ? this[one] : Format(many, count.ToString("N0", Culture));

    // MARK: Now

    /// <summary>In place of the list of devices: that there are none, or what is missing to know them.</summary>
    public string NoDevices(NetworkState state) => state.Connection switch
    {
        ConnectionState.Starting => this[K.SubtitleConnecting],
        ConnectionState.Connected => this[state.HubReachable ? K.NoDevices : K.DevicesWithoutHub],
        _ => this[K.DevicesWithoutAgent],
    };

    /// <summary>The one sentence at the top: what is wrong, or that nothing is.</summary>
    public string Headline(NowModel now, NetworkState state)
    {
        if (state.Connection != ConnectionState.Connected || !state.HubReachable) return HeaderTitle(state);
        return now.Situation switch
        {
            Situation.Failed => Counted(now.Failures.Count, K.NowOneFailed, K.NowFailed),
            Situation.Stuck => Counted(now.Stuck, K.NowOneStuck, K.NowStuck),
            _ => this[K.NowFine],
        };
    }

    /// <summary>"3 jobs compute, 2 wait. 9 done today."</summary>
    public string Summary(NowModel now, NetworkState state)
    {
        if (state.Connection != ConnectionState.Connected || !state.HubReachable) return HeaderSubtitle(state);
        var running = Counted(now.Running, K.NowOneRuns, K.NowRun);
        var text = (now.Running, now.Waiting) switch
        {
            (0, 0) => this[K.NowNothingRuns],
            (0, _) => Counted(now.Waiting, K.NowOneJobWaits, K.NowJobsWait),
            (_, 0) => running + ".",
            _ => running + ", " + Counted(now.Waiting, K.NowOneWaits, K.NowWait),
        };
        return now.DoneToday is > 0 and var done ? text + " " + Format(K.NowDoneToday, done.ToString("N0", Culture)) : text;
    }

    /// <summary>"Failed on pc · 5 min ago · exit code 1".</summary>
    public string FailureDetail(Job job, DateTimeOffset now)
    {
        var parts = new List<string> { job.Device is { } device ? Format(K.JobOnDevice, StateName(job.State), device) : StateName(job.State) };
        if (job.Finished is { } at) parts.Add(Ago(at, now));
        if (job.State == JobState.Failed && job.ExitCode is { } code) parts.Add(ExitText(code));
        return string.Join(Separator, parts);
    }

    /// <summary>What an exit code says: 137 is a program stopped by force, as happens when memory runs out.</summary>
    string ExitText(int code) => code == 137 ? this[K.ExitMemory] : Format(K.ExitCode, code);

    /// <summary>"done by 14:53", with the date when that is another day; null when nobody can tell.</summary>
    public string? DoneBy(DateTimeOffset? finish, DateTimeOffset now) =>
        finish is { } at ? Format(K.DoneBy, FinishedAt(at, now)) : null;

    /// <summary>When a running job will be done; null without a forecast or once it takes longer.</summary>
    /// <param name="withDelay">What it takes longer than usual stands behind it, as with a train: "done by 14:53 (+4 min)".</param>
    public string? DoneBy(RunningJob running, DateTimeOffset now, bool withDelay = true)
    {
        if (running.Remaining is not { } left) return null;
        return withDelay && Delay(running.Job.OwnEstimate) is { } delay ? Format(K.DoneByLater, FinishedAt(now + left, now), Length(delay)) : DoneBy(now + left, now);
    }

    /// <summary>
    /// Why a waiting job has not started. When no device fits it, that comes first, with the reason
    /// once if it is the same everywhere, else per device.
    /// </summary>
    public string QueueReason(QueuedJob queued)
    {
        var job = queued.Job;
        if (!queued.Stuck) return WaitsFor(job) ?? WaitingReason(job) ?? StateName(job.State);
        var reasons = job.Estimates.Where(e => e.Reason is not null || e.ReasonCode is not null)
            .Where(e => job.Placement?.Device is not { } bound || e.Device == bound)
            .Select(e => (e.Device, Text: Reason(e.ReasonCode, e.Reason))).ToList();
        var why = reasons.Select(r => r.Text).Distinct().Count() switch
        {
            0 => WaitingReason(job),
            1 => reasons[0].Text,
            _ => string.Join(", ", reasons.Select(r => r.Device + ": " + r.Text)),
        };
        return why is null ? this[K.StuckNoReason] : Format(K.StuckBecause, why);
    }

    // MARK: Assigning

    /// <summary>"by hand: vps · put first"; null when the hub decides alone.</summary>
    public string? PlacementNote(Job job)
    {
        if (job.Placement is not { } placement) return null;
        var parts = new List<string>();
        if (placement.Device is { } device) parts.Add(Format(K.PlacedByHand, device));
        if (placement.First) parts.Add(this[K.PlacedFirst]);
        return parts.Count == 0 ? null : string.Join(Separator, parts);
    }

    /// <summary>What the hub would do by itself: "currently mac, done in 5 min".</summary>
    public string AutomaticDetail(AssignModel model) =>
        model.Best is { Finish: { } finish } best ? Format(K.AssignAutomaticDetail, best.Device, MinutesUp(finish)) : this[K.AssignAutomaticNone];

    /// <summary>"free in 3 min · done in 5 min", or what keeps the job off the device.</summary>
    public string AssignDetail(AssignOption option, NetworkState state, DateTimeOffset now)
    {
        if (option.Estimate is not { } e || e.ReasonCode?.Code == "pinned_elsewhere")
            return state.Devices.FirstOrDefault(d => d.Name == option.Device) is { } device ? DeviceStatus(device, state, now) : "";
        if (option.Kind is AssignKind.Blocked or AssignKind.Impossible) return Reason(e.ReasonCode, e.Reason);
        var first = option.Kind switch
        {
            AssignKind.Asleep => this[K.AssignAsleep],
            AssignKind.Busy => e.Wait is { } wait && wait > TimeSpan.Zero ? Format(K.AssignFreeIn, MinutesUp(wait)) : this[K.AssignBusy],
            _ => this[K.AssignFree],
        };
        return e.Finish is { } finish ? first + Separator + Format(K.AssignDoneIn, MinutesUp(finish)) : first;
    }

    /// <summary>What the button does with the chosen device; null stands for "automatic".</summary>
    public string AssignButton(AssignOption? option, bool force) => option switch
    {
        null => this[K.AssignLetHub],
        { Kind: AssignKind.Asleep } => Format(K.AssignWake, option.Device),
        { Kind: AssignKind.Free } => Format(K.AssignStart, option.Device),
        _ when force && option.CanForce => Format(K.AssignAnyway, option.Device),
        _ => Format(K.AssignReserve, option.Device),
    };

    /// <summary>What the choice costs, before it is made; null when there is nothing to say.</summary>
    public string? AssignHint(AssignOption? option, DeviceEstimate? best, bool force, NetworkState state, DateTimeOffset now)
    {
        if (option is null) return null;
        var forced = force && option.CanForce;
        if (option.Estimate?.ReasonCode?.Code == "too_slow") return Format(K.AssignTooSlow, option.Device);
        if (option.Kind == AssignKind.Busy && forced) return Format(K.AssignSlowsOthers, option.Device);
        if (option.Kind == AssignKind.Blocked)
            return Format(forced ? K.AssignStartsAnyway : K.AssignWaitsFor, option.Device, AssignDetail(option, state, now));
        return option.Later is { } later && best is not null ? Format(K.AssignLater, MinutesUp(later), best.Device) : null;
    }

    // MARK: Computing on until a time

    /// <summary>"23:00" or "Tomorrow 07:00".</summary>
    public string ExtensionTimeName(ExtensionTime time) =>
        time.Tomorrow ? Format(K.ExtendTomorrow, TimeOfDay(time.Until)) : TimeOfDay(time.Until);

    /// <summary>What the exception does and what comes after it.</summary>
    public string ExtendEffect(Device device, DateTimeOffset now)
    {
        var then = (device.ExtensionAt(now)?.Then ?? device.Paused) switch
        {
            PauseMode.AfterJob => K.ExtendThenAfterJob,
            PauseMode.Now => K.ExtendThenPaused,
            _ => K.ExtendThenNormal,
        };
        return Format(K.ExtendMeanwhile, device.Name) + " " + Format(then, device.Name);
    }

    /// <summary>"Exception until 01:00, set on mac"; null without one.</summary>
    public string? ExtensionNote(Device device, DateTimeOffset now) => device.ExtensionAt(now) switch
    {
        null => null,
        { By: { } by } e => Format(K.ExtendedBy, TimeOfDay(e.Until), by),
        { } e => Format(K.Extended, TimeOfDay(e.Until)),
    };

    /// <summary>"Exception until 01:00", without who set it.</summary>
    public string? ExtensionShort(Device device, DateTimeOffset now) =>
        device.ExtensionAt(now) is { } e ? Format(K.Extended, TimeOfDay(e.Until)) : null;

    /// <summary>The short form beside a device's name: "until 01:00".</summary>
    public string? ExtensionMark(Device device, DateTimeOffset now) =>
        device.ExtensionAt(now) is { } e ? Format(K.ExtendedShort, TimeOfDay(e.Until)) : null;
}
