using PCN.Core.Models;

namespace PCN.Core.Display;

/// <summary>
/// The sign in front of a device or a job. Each has its own shape, so the state never hangs on
/// the color alone.
/// </summary>
public enum Mark
{
    /// <summary>Computes: a filled circle in the accent.</summary>
    Computing,
    /// <summary>Failed: a red cross.</summary>
    Failed,
    /// <summary>Out of the ordinary: an amber diamond.</summary>
    Special,
    /// <summary>Done: a grey tick.</summary>
    Done,
    /// <summary>Waits or is ready: a hollow ring.</summary>
    Waiting,
    /// <summary>Away: the ring, fainter.</summary>
    Away,
    /// <summary>Takes no jobs: two bars.</summary>
    Paused,
}

public static class Marks
{
    public static Mark Of(DeviceShow device) => device switch
    {
        DeviceShow.Computing => Mark.Computing,
        DeviceShow.Paused or DeviceShow.Blocked => Mark.Paused,
        DeviceShow.Offline or DeviceShow.NotSetUp => Mark.Away,
        _ => Mark.Waiting,
    };

    public static Mark Of(JobState job) => job switch
    {
        JobState.Assigned or JobState.Running => Mark.Computing,
        JobState.Failed or JobState.TimedOut or JobState.Lost => Mark.Failed,
        JobState.Succeeded => Mark.Done,
        JobState.Cancelled => Mark.Away,
        _ => Mark.Waiting,
    };
}
