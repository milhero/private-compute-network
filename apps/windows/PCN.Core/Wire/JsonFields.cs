using System.Text.Json;
using PCN.Core.Models;

namespace PCN.Core.Wire;

/// <summary>
/// Field readers that never throw. The agent and hub are written in Go and evolve independently of
/// this app, so decoding is tolerant: unknown fields are ignored, a missing, null or malformed
/// optional field falls back to a default, and a single broken element never discards a whole list.
/// </summary>
internal static class JsonFields
{
    public static bool TryField(this JsonElement obj, string name, out JsonElement value)
    {
        if (obj.ValueKind == JsonValueKind.Object && obj.TryGetProperty(name, out value)) return true;
        value = default;
        return false;
    }

    public static string? String(this JsonElement obj, string name) =>
        obj.TryField(name, out var v) && v.ValueKind == JsonValueKind.String ? v.GetString() : null;

    /// <summary>A string, with the empty string read as null (the counterpart of Go's omitempty).</summary>
    public static string? NonEmptyString(this JsonElement obj, string name) =>
        obj.String(name) is { Length: > 0 } text ? text : null;

    public static bool Bool(this JsonElement obj, string name) =>
        obj.TryField(name, out var v) && v.ValueKind == JsonValueKind.True;

    public static double Double(this JsonElement obj, string name) =>
        obj.TryField(name, out var v) && v.ValueKind == JsonValueKind.Number && v.TryGetDouble(out var d) && double.IsFinite(d) ? d : 0;

    public static int Int(this JsonElement obj, string name)
    {
        if (!obj.TryField(name, out var v) || v.ValueKind != JsonValueKind.Number) return 0;
        if (v.TryGetInt32(out var i)) return i;
        return v.TryGetDouble(out var d) && d is >= int.MinValue and <= int.MaxValue ? (int)d : 0;
    }

    public static int? OptionalInt(this JsonElement obj, string name) =>
        obj.TryField(name, out var v) && v.ValueKind == JsonValueKind.Number && v.TryGetInt32(out var i) ? i : null;

    /// <summary>A size in bytes: an integer, or a string such as "4G".</summary>
    public static long Size(this JsonElement obj, string name)
    {
        if (!obj.TryField(name, out var v)) return 0;
        return v.ValueKind switch
        {
            JsonValueKind.Number when v.TryGetInt64(out var l) => l,
            JsonValueKind.Number when v.TryGetDouble(out var d) && d >= 0 && d < long.MaxValue => (long)d,
            JsonValueKind.String => ByteSize.Parse(v.GetString()) ?? 0,
            _ => 0,
        };
    }

    public static DateTimeOffset? Time(this JsonElement obj, string name) => Rfc3339.Parse(obj.String(name));

    /// <summary>A Go duration; zero, negative or malformed values mean "not set".</summary>
    public static TimeSpan? Duration(this JsonElement obj, string name) =>
        GoDuration.Parse(obj.String(name)) is { } d && d > TimeSpan.Zero ? d : null;

    /// <summary>A length that may be negative, such as what a factor adds to a run.</summary>
    public static TimeSpan? SignedDuration(this JsonElement obj, string name) => GoDuration.Parse(obj.String(name));

    public static IReadOnlyList<string> StringList(this JsonElement obj, string name)
    {
        if (!obj.TryField(name, out var v) || v.ValueKind != JsonValueKind.Array) return [];
        var list = new List<string>();
        foreach (var item in v.EnumerateArray())
        {
            if (item.ValueKind == JsonValueKind.String && item.GetString() is { } s) list.Add(s);
        }
        return list;
    }

    /// <summary>Reads a list, keeping every element that reads and dropping the rest. Go's null list is empty.</summary>
    public static IReadOnlyList<T> List<T>(this JsonElement array, Func<JsonElement, T?> read) where T : class
    {
        if (array.ValueKind != JsonValueKind.Array) return [];
        var list = new List<T>();
        foreach (var item in array.EnumerateArray())
        {
            if (read(item) is { } value) list.Add(value);
        }
        return list;
    }

    public static IReadOnlyList<T> List<T>(this JsonElement obj, string name, Func<JsonElement, T?> read) where T : class =>
        obj.TryField(name, out var v) ? v.List(read) : [];
}
