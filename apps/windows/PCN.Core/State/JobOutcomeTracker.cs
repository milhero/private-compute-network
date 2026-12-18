using PCN.Core.Models;

namespace PCN.Core.State;

/// <summary>
/// Decides which jobs just finished, so the app can notify about each exactly once.
/// <para>
/// A job is reported when it reaches a terminal state that this session saw coming (it was queued
/// or running before), or when it shows up already finished but finished after the app started
/// (it was quick, or the app missed its updates). Jobs that were already done at launch stay
/// quiet. Cancelled jobs are never reported; someone cancelled them on purpose.
/// </para>
/// </summary>
public sealed class JobOutcomeTracker(DateTimeOffset since)
{
    private readonly Dictionary<string, JobState> lastState = [];
    private readonly HashSet<string> settled = [];

    /// <summary>Records the job's current state. Returns true when the job just finished and should be reported.</summary>
    public bool Observe(Job job)
    {
        lastState.TryGetValue(job.Id, out var previous);
        var seenBefore = lastState.ContainsKey(job.Id);
        lastState[job.Id] = job.State;
        if (!job.State.IsTerminal() || !settled.Add(job.Id)) return false;

        if (job.State == JobState.Cancelled) return false;
        if (seenBefore) return !previous.IsTerminal();
        return job.Finished is { } finished && finished >= since;
    }

    /// <summary>Forgets jobs that are no longer in the newest-first job list, so memory stays bounded.</summary>
    public void Prune(IReadOnlySet<string> keep)
    {
        foreach (var id in lastState.Keys.Where(id => !keep.Contains(id)).ToList()) lastState.Remove(id);
        settled.IntersectWith(keep);
    }
}
