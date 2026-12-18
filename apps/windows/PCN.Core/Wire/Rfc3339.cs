using System.Globalization;
using System.Text.RegularExpressions;

namespace PCN.Core.Wire;

/// <summary>
/// Reads times such as "2026-12-17T21:18:03Z" or "2026-12-17T21:18:03.123456789+01:00".
/// Go writes up to nine fractional digits, more than <see cref="DateTimeOffset"/> parsing accepts,
/// so the text is taken apart by hand. Digits beyond 100 ns are dropped.
/// </summary>
public static partial class Rfc3339
{
    /// <summary>Anything before 1971 cannot be a real event time; Go's zero time (year 1) means "not set".</summary>
    private static readonly DateTimeOffset NotSetBefore = new(1971, 1, 1, 0, 0, 0, TimeSpan.Zero);

    public static DateTimeOffset? Parse(string? text)
    {
        if (string.IsNullOrEmpty(text)) return null;
        var m = Pattern().Match(text);
        if (!m.Success) return null;

        try
        {
            var offset = TimeSpan.Zero;
            if (m.Groups["sign"].Success)
            {
                offset = new TimeSpan(Number(m, "oh"), Number(m, "om"), 0);
                if (m.Groups["sign"].Value == "-") offset = -offset;
            }
            var time = new DateTimeOffset(
                Number(m, "y"), Number(m, "mo"), Number(m, "d"),
                Number(m, "h"), Number(m, "mi"), Number(m, "s"), offset);
            if (m.Groups["frac"].Success)
            {
                var digits = m.Groups["frac"].Value;
                digits = digits.Length > 7 ? digits[..7] : digits.PadRight(7, '0');
                time = time.AddTicks(long.Parse(digits, CultureInfo.InvariantCulture));
            }
            return time < NotSetBefore ? null : time;
        }
        catch (ArgumentOutOfRangeException)
        {
            // Month 13, an offset past 14 hours and the like.
            return null;
        }
    }

    private static int Number(Match m, string group) => int.Parse(m.Groups[group].Value, CultureInfo.InvariantCulture);

    [GeneratedRegex(
        @"^(?<y>[0-9]{4})-(?<mo>[0-9]{2})-(?<d>[0-9]{2})[Tt ](?<h>[0-9]{2}):(?<mi>[0-9]{2}):(?<s>[0-9]{2})(?:\.(?<frac>[0-9]+))?(?:[Zz]|(?<sign>[+-])(?<oh>[0-9]{2}):(?<om>[0-9]{2}))\z",
        RegexOptions.CultureInvariant)]
    private static partial Regex Pattern();
}
