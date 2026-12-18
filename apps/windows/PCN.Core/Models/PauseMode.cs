namespace PCN.Core.Models;

/// <summary>Whether a device takes new jobs. Mirrors <c>api.PauseMode</c>.</summary>
public enum PauseMode
{
    /// <summary>Not paused (sent as the empty string).</summary>
    Off,
    /// <summary>Takes no new jobs from now on.</summary>
    Now,
    /// <summary>Finishes the jobs it has, then takes no new ones.</summary>
    AfterJob,
}

public static class PauseModes
{
    /// <summary>Reads the wire value. A newer agent might add modes; any non-empty value still means paused.</summary>
    public static PauseMode Parse(string? text) => text switch
    {
        null or "" => PauseMode.Off,
        "now" => PauseMode.Now,
        "after-job" => PauseMode.AfterJob,
        _ => PauseMode.Now,
    };

    public static string ToWire(this PauseMode mode) => mode switch
    {
        PauseMode.Now => "now",
        PauseMode.AfterJob => "after-job",
        _ => "",
    };

    public static bool IsPaused(this PauseMode mode) => mode != PauseMode.Off;
}
