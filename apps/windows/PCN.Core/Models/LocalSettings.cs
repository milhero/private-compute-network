using System.Text;
using System.Text.Json;

namespace PCN.Core.Models;

/// <summary>What this PC does while someone uses it.</summary>
public enum WhileActive
{
    /// <summary>Office work slows nothing; games and a busy GPU still keep new jobs away.</summary>
    Full,
    /// <summary>Jobs run throttled and at low priority while someone works at the PC.</summary>
    Gentle,
    /// <summary>No new job starts while someone works at the PC.</summary>
    Away,
}

public static class WhileActiveModes
{
    public static WhileActive? Parse(string? text) => text switch
    {
        "full" => WhileActive.Full,
        "gentle" => WhileActive.Gentle,
        "away" => WhileActive.Away,
        _ => null,
    };

    public static string ToWire(this WhileActive mode) => mode switch
    {
        WhileActive.Gentle => "gentle",
        WhileActive.Away => "away",
        _ => "full",
    };
}

/// <summary>The device settings the agent lets the app change, with the bounds of this PC.</summary>
public sealed record LocalSettings
{
    public WhileActive WhileActive { get; init; }
    /// <summary>The modes this device supports, in order.</summary>
    public IReadOnlyList<WhileActive> Modes { get; init; } = [];
    public LocalLimits Limits { get; init; } = new();
    public long CacheLimit { get; init; }
    public LocalHardware Hardware { get; init; } = new();
}

public sealed record LocalLimits
{
    public double Cpus { get; init; }
    public long Memory { get; init; }
    public bool Gpu { get; init; }
}

/// <summary>What the agent sees of this PC; inside WSL that is the WSL machine.</summary>
public sealed record LocalHardware
{
    public int Cpus { get; init; }
    public long Memory { get; init; }
    /// <summary>The memory of the whole PC when the agent sees only WSL's share; 0 when unknown.</summary>
    public long HostMemory { get; init; }
    public bool Gpu { get; init; }
    public long DiskFree { get; init; }
    public long CacheUsed { get; init; }
}

/// <summary>A change to the device settings; only the fields that are set are sent.</summary>
public sealed record LocalSettingsUpdate
{
    public WhileActive? WhileActive { get; init; }
    public double? Cpus { get; init; }
    public long? Memory { get; init; }
    public bool? Gpu { get; init; }
    public long? CacheLimit { get; init; }

    public byte[] ToJsonUtf8()
    {
        using var buffer = new MemoryStream();
        using (var w = new Utf8JsonWriter(buffer))
        {
            w.WriteStartObject();
            if (WhileActive is { } mode) w.WriteString("while_active", mode.ToWire());
            if (Cpus is not null || Memory is not null || Gpu is not null)
            {
                w.WriteStartObject("limits");
                if (Cpus is { } cpus) w.WriteNumber("cpus", cpus);
                if (Memory is { } memory) w.WriteNumber("memory", memory);
                if (Gpu is { } gpu) w.WriteBoolean("gpu", gpu);
                w.WriteEndObject();
            }
            if (CacheLimit is { } cache) w.WriteNumber("cache_limit", cache);
            w.WriteEndObject();
        }
        return buffer.ToArray();
    }

    public override string ToString() => Encoding.UTF8.GetString(ToJsonUtf8());
}
