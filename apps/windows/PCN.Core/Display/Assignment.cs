using PCN.Core.Models;
using PCN.Core.State;

namespace PCN.Core.Display;

/// <summary>What giving a waiting job to a device would do.</summary>
public enum AssignKind
{
    /// <summary>It starts at once.</summary>
    Free,
    /// <summary>It starts once the device has room.</summary>
    Busy,
    /// <summary>The hub wakes the device, then it starts.</summary>
    Asleep,
    /// <summary>The device takes no jobs at the moment: paused, in use or off.</summary>
    Blocked,
    /// <summary>The device can never run it.</summary>
    Impossible,
}

/// <param name="Later">How much later than on the best device the job would be done; null when it is not worth a word.</param>
public sealed record AssignOption(string Device, AssignKind Kind, DeviceEstimate? Estimate, TimeSpan? Later)
{
    /// <summary>The job can start there although the device takes no other jobs now.</summary>
    public bool CanForce => Estimate is { CanForce: true } && (Kind is AssignKind.Busy or AssignKind.Blocked);
}

/// <summary>The devices a waiting job can be given to, and what the hub would do with it by itself.</summary>
/// <param name="Best">The device the hub's forecast has in front; null when none can take the job now.</param>
public sealed record AssignModel(DeviceEstimate? Best, IReadOnlyList<AssignOption> Options);

public static class Assignment
{
    private static readonly TimeSpan WorthAWord = TimeSpan.FromMinutes(1);

    public static AssignModel Build(Job job, NetworkState state)
    {
        var best = Now.Best(job);
        var options = state.SortedDevices.Where(d => d.RunsJobs && (d.Online || d.LastSeen is not null)).Select(d =>
        {
            var estimate = job.Estimates.FirstOrDefault(e => e.Device == d.Name);
            var later = estimate?.Eligible == true && estimate.Device != best?.Device ? estimate.Finish - best?.Finish : null;
            return new AssignOption(d.Name, KindOf(d, estimate), estimate, later >= WorthAWord ? later : null);
        }).ToList();
        return new AssignModel(best, options);
    }

    private static AssignKind KindOf(Device device, DeviceEstimate? estimate)
    {
        // Bound to another device, the job has no forecast here; what the device does now tells enough.
        if (estimate is null || estimate.ReasonCode?.Code == "pinned_elsewhere")
        {
            return Sidebar.Show(device) switch
            {
                DeviceShow.Ready => AssignKind.Free,
                DeviceShow.Computing => device.Running.Count >= device.Limits.MaxJobs ? AssignKind.Busy : AssignKind.Free,
                _ => AssignKind.Blocked,
            };
        }
        if (Now.IsImpossible(estimate)) return AssignKind.Impossible;
        if (!estimate.Eligible) return AssignKind.Blocked;
        return estimate.Wake is not null ? AssignKind.Asleep : estimate.Busy ? AssignKind.Busy : AssignKind.Free;
    }
}
