namespace PCN.Core.Models;

/// <summary>What a device measured over time and what the hub learned from it. Mirrors <c>api.DeviceMeasurements</c>.</summary>
public sealed record DeviceMeasurements
{
    /// <summary>Minutes or hours, oldest first.</summary>
    public IReadOnlyList<MeasurePoint> Points { get; init; } = [];
    /// <summary>How much longer a job takes beside others that use all cores: 0.8 is 80 %.</summary>
    public double Slowdown { get; init; }
    public IReadOnlyList<Influence> Influences { get; init; } = [];
    /// <summary>How many measured runs the hub could learn from.</summary>
    public int Runs { get; init; }
}

/// <summary>One minute or hour of a device, its values by name.</summary>
public sealed record MeasurePoint(DateTimeOffset At, IReadOnlyDictionary<string, Measure> Values);

public readonly record struct Measure(int Samples, double Mean);

/// <summary>
/// A measured value that changes how long jobs take: by <paramref name="Effect"/> (0.1 is 10 %
/// longer) when it is one <paramref name="Spread"/> above its <paramref name="Mean"/>.
/// </summary>
public sealed record Influence(string Sensor, double Effect, double Mean, double Spread);
