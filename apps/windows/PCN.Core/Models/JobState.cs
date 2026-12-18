namespace PCN.Core.Models;

/// <summary>Lifecycle state of a job. Mirrors <c>api.JobState</c>.</summary>
public enum JobState
{
    Unknown,
    Queued,
    Assigned,
    Running,
    Succeeded,
    Failed,
    Cancelled,
    TimedOut,
    Lost,
}

public static class JobStates
{
    public static JobState Parse(string? text) => text switch
    {
        "queued" => JobState.Queued,
        "assigned" => JobState.Assigned,
        "running" => JobState.Running,
        "succeeded" => JobState.Succeeded,
        "failed" => JobState.Failed,
        "cancelled" => JobState.Cancelled,
        "timed_out" => JobState.TimedOut,
        "lost" => JobState.Lost,
        _ => JobState.Unknown,
    };

    public static string ToWire(this JobState state) => state switch
    {
        JobState.Queued => "queued",
        JobState.Assigned => "assigned",
        JobState.Running => "running",
        JobState.Succeeded => "succeeded",
        JobState.Failed => "failed",
        JobState.Cancelled => "cancelled",
        JobState.TimedOut => "timed_out",
        JobState.Lost => "lost",
        _ => "",
    };

    /// <summary>No further transition is possible.</summary>
    public static bool IsTerminal(this JobState state) =>
        state is JobState.Succeeded or JobState.Failed or JobState.Cancelled or JobState.TimedOut or JobState.Lost;

    /// <summary>The job occupies a device (it may still be fetching its inputs).</summary>
    public static bool IsActive(this JobState state) => state is JobState.Assigned or JobState.Running;

    /// <summary>The job ended without success, excluding a deliberate cancel.</summary>
    public static bool IsFailure(this JobState state) => state is JobState.Failed or JobState.TimedOut or JobState.Lost;
}
