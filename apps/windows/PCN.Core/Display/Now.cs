using PCN.Core.Models;
using PCN.Core.State;

namespace PCN.Core.Display;

/// <summary>The one thing the page "Now" says first.</summary>
public enum Situation
{
    Fine,
    /// <summary>A job failed and nobody has settled it yet.</summary>
    Failed,
    /// <summary>A waiting job fits no device at all.</summary>
    Stuck,
}

/// <summary>What the network does at the moment: what went wrong, each device, and what waits.</summary>
public sealed record NowModel
{
    public required int Running { get; init; }
    public required int Waiting { get; init; }
    /// <summary>Jobs that succeeded since midnight; null when not all of today's jobs are known.</summary>
    public int? DoneToday { get; init; }
    /// <summary>Failed jobs that are still open, newest first.</summary>
    public required IReadOnlyList<Job> Failures { get; init; }
    /// <summary>This device first, then the others by name. Devices that were never online are left out.</summary>
    public required IReadOnlyList<NowDevice> Devices { get; init; }
    /// <summary>Waiting jobs in the order the hub takes them.</summary>
    public required IReadOnlyList<QueuedJob> Queue { get; init; }

    public int Stuck => Queue.Count(q => q.Stuck);

    public Situation Situation => Failures.Count > 0 ? Situation.Failed : Stuck > 0 ? Situation.Stuck : Situation.Fine;
}

public sealed record NowDevice(Device Device, DeviceShow State, bool IsThisDevice, IReadOnlyList<RunningJob> Jobs);

/// <param name="Progress">0 to 1 of the forecast; null without one.</param>
public sealed record RunningJob(Job Job, double? Progress, TimeSpan? Remaining, bool Overrun);

/// <param name="Number">Its place in the queue, from 1.</param>
/// <param name="Finish">When it would be done if nothing before it took a device away; null when nobody can tell.</param>
/// <param name="Stuck">No device of the network fits it, whatever it waits for.</param>
public sealed record QueuedJob(Job Job, int Number, DateTimeOffset? Finish, bool Stuck);

public static class Now
{
    /// <summary>How long a failed job stays on the page when nobody settles it.</summary>
    public static readonly TimeSpan FailuresFor = TimeSpan.FromHours(24);

    /// <summary>Reasons that no amount of waiting changes.</summary>
    private static readonly HashSet<string> Lasting =
    [
        "wrong_project", "avoided", "arch", "vps_only", "away_from_home", "not_isolated", "no_gpu", "agent_outdated",
        "too_few_cpus", "too_little_memory", "no_toolbox", "no_device",
    ];

    /// <param name="earlier">Finished jobs from the hub's history, at least those since midnight; the live ones win over them.</param>
    /// <param name="complete">Whether <paramref name="earlier"/> holds all of today's jobs.</param>
    /// <param name="settled">The failed jobs the user is done with.</param>
    public static NowModel Build(NetworkState state, IReadOnlyList<Job> earlier, bool complete, IReadOnlyCollection<string> settled, DateTimeOffset now, TimeZoneInfo zone)
    {
        var jobs = Merged(earlier, state.Jobs);
        var (midnight, _) = Zones.Day(now, zone);
        var running = state.RunningJobs;
        var fetched = state.LastHubUpdate ?? now;
        return new NowModel
        {
            Running = running.Count,
            Waiting = state.QueuedJobs.Count,
            DoneToday = complete ? jobs.Count(j => j.State == JobState.Succeeded && j.Finished >= midnight) : null,
            Failures = Failures(jobs, settled, now),
            Devices = state.SortedDevices.Where(d => d.RunsJobs).Select(d => new NowDevice(d, Sidebar.Show(d), d.Name == state.ThisDeviceName,
                    running.Where(j => j.Device == d.Name).Select(j => Progress(j, now)).ToList()))
                .Where(d => d.State != DeviceShow.NotSetUp).ToList(),
            Queue = state.QueuedJobs.Select((j, i) => new QueuedJob(j, i + 1, Best(j)?.Finish is { } f ? fetched + f : null, IsStuck(j))).ToList(),
        };
    }

    /// <summary>Two lists as one; a job in both is taken from the second, the newer one.</summary>
    public static IReadOnlyList<Job> Merged(IReadOnlyList<Job> earlier, IReadOnlyList<Job> live)
    {
        var byId = new Dictionary<string, Job>();
        foreach (var job in earlier) byId[job.Id] = job;
        foreach (var job in live) byId[job.Id] = job;
        return byId.Values.ToList();
    }

    /// <summary>
    /// Of each job the last run, if it failed within a day and nobody settled it. A run that came
    /// after it and passed, or is under way, settles it too.
    /// </summary>
    private static List<Job> Failures(IReadOnlyList<Job> jobs, IReadOnlyCollection<string> settled, DateTimeOffset now) =>
        jobs.Where(j => j.State != JobState.Cancelled)
            .GroupBy(j => (j.Spec.Project, Texts.JobTitle(j)))
            .Select(g => g.MaxBy(j => j.Created ?? DateTimeOffset.MinValue)!)
            .Where(j => j.State.IsFailure() && j.Finished is { } at && now - at < FailuresFor && !settled.Contains(j.Id))
            .OrderByDescending(j => j.Finished)
            .ToList();

    public static RunningJob Progress(Job job, DateTimeOffset now)
    {
        if (job.Elapsed(now) is not { } elapsed) return new RunningJob(job, null, null, false);
        if (job.Remaining(now) is { } left) return new RunningJob(job, elapsed / (elapsed + left), left, false);
        return job.PastForecast(now) && (job.Ends is not null || job.Forecast > TimeSpan.Zero)
            ? new RunningJob(job, 1, null, true)
            : new RunningJob(job, null, null, false);
    }

    /// <summary>The device that would be done with the job first; null when none can take it now.</summary>
    public static DeviceEstimate? Best(Job job) =>
        job.Estimates.Where(e => e is { Eligible: true, Finish: not null }).MinBy(e => e.Finish);

    /// <summary>Every device is ruled out for a reason that stays.</summary>
    public static bool IsStuck(Job job)
    {
        if (job.WaitingReason?.Code == "no_device") return true;
        // A person who bound the job to one device can free it again; only that device counts meanwhile.
        var bound = job.Placement?.Device;
        var left = job.Estimates.Where(e => bound is null || e.Device == bound).ToList();
        return left.Count > 0 && left.All(IsImpossible);
    }

    /// <summary>The device can never run the job as both are now.</summary>
    public static bool IsImpossible(DeviceEstimate e) =>
        e is { Eligible: false, CanForce: false } && e.ReasonCode is { } reason && Lasting.Contains(reason.Code);
}
