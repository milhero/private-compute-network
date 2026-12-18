using System.Globalization;

namespace PCN.Core.Wire;

/// <summary>
/// Sizes travel as plain integers, but the hub also accepts strings such as "512M" or "4G"
/// (binary units), so both are read.
/// </summary>
public static class ByteSize
{
    /// <summary>A plain integer or a number followed by K, M, G or T (binary units), like the hub.</summary>
    public static long? Parse(string? text)
    {
        if (text is null) return null;
        var value = text.Trim().ToUpperInvariant();
        if (value.EndsWith('B')) value = value[..^1];
        if (value.EndsWith('I')) value = value[..^1];
        if (value.Length == 0) return null;

        var multiplier = value[^1] switch
        {
            'K' => 1L << 10,
            'M' => 1L << 20,
            'G' => 1L << 30,
            'T' => 1L << 40,
            _ => 1L,
        };
        if (multiplier != 1) value = value[..^1];
        if (!double.TryParse(value, NumberStyles.AllowDecimalPoint, CultureInfo.InvariantCulture, out var number) || number < 0)
            return null;
        var bytes = number * multiplier;
        return bytes >= long.MaxValue ? long.MaxValue : (long)bytes;
    }
}
