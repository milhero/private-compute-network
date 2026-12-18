namespace PCN.Core.Models;

/// <summary>The mean CPU load of each recent minute per device; a minute without heartbeats has no point.</summary>
public sealed record LoadHistory(int Minutes, IReadOnlyDictionary<string, IReadOnlyList<LoadPoint>> Devices)
{
    public static readonly LoadHistory Empty = new(60, new Dictionary<string, IReadOnlyList<LoadPoint>>());

    public IReadOnlyList<LoadPoint> For(string device) => Devices.TryGetValue(device, out var points) ? points : [];
}

public sealed record LoadPoint(DateTimeOffset At, double CpuPercent);
