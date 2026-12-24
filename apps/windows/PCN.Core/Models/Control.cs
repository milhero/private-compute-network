namespace PCN.Core.Models;

/// <summary>
/// An exception from pausing: the device computes until <see cref="Until"/>, whatever pauses it
/// meanwhile, such as a home automation at night. Mirrors <c>api.Extension</c>.
/// </summary>
/// <param name="By">The device that asked for it; null when the hub did not say.</param>
/// <param name="Then">The pause that takes over at the end; off when the device just carries on.</param>
public sealed record Extension(DateTimeOffset Until, string? By, PauseMode Then);

/// <summary>What a person decided about where and when a waiting job runs. Mirrors <c>api.Placement</c>.</summary>
public sealed record Placement
{
    /// <summary>Everything is left to the hub.</summary>
    public static readonly Placement None = new();

    /// <summary>The only device the job may run on; null leaves the choice to the hub.</summary>
    public string? Device { get; init; }
    /// <summary>Start on <see cref="Device"/> although it is paused, in use or full.</summary>
    public bool Force { get; init; }
    /// <summary>Before all other waiting jobs.</summary>
    public bool First { get; init; }
    /// <summary>The device the decision came from; null when the job was submitted for that device.</summary>
    public string? By { get; init; }
}
