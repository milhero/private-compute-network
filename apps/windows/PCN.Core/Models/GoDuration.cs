using System.Globalization;

namespace PCN.Core.Models;

/// <summary>
/// Go duration strings such as "30m0s", "1h2m3.5s", "250ms" or "-1.5h", which is how the hub
/// encodes every duration on the wire.
/// </summary>
public static class GoDuration
{
    /// <summary>Parses a Go duration. Returns null when the text is not a valid Go duration.</summary>
    public static TimeSpan? Parse(string? text)
    {
        if (text is null) return null;
        var s = text.Trim();
        var i = 0;
        var sign = 1.0;
        if (s.Length > 0 && s[0] is '-' or '+')
        {
            sign = s[0] == '-' ? -1 : 1;
            i = 1;
        }
        // Go accepts a bare "0" without unit.
        if (s.AsSpan(i).SequenceEqual("0")) return TimeSpan.Zero;
        if (i >= s.Length) return null;

        double seconds = 0;
        while (i < s.Length)
        {
            var start = i;
            while (i < s.Length && IsNumberChar(s[i])) i++;
            var number = s[start..i];
            if (number.Length == 0 || number == ".") return null;
            // Go allows "1." and ".5".
            if (number.EndsWith('.')) number += "0";
            if (!double.TryParse(number, NumberStyles.AllowDecimalPoint, CultureInfo.InvariantCulture, out var value))
                return null;

            start = i;
            while (i < s.Length && !IsNumberChar(s[i])) i++;
            var scale = s[start..i] switch
            {
                "ns" => 1e-9,
                "us" or "µs" or "μs" => 1e-6, // micro sign and Greek mu, as Go accepts both
                "ms" => 1e-3,
                "s" => 1.0,
                "m" => 60.0,
                "h" => 3600.0,
                _ => double.NaN,
            };
            if (double.IsNaN(scale)) return null;
            seconds += value * scale;
        }

        var ticks = Math.Round(sign * seconds * TimeSpan.TicksPerSecond);
        if (double.IsNaN(ticks) || Math.Abs(ticks) >= TimeSpan.MaxValue.Ticks) return null;
        return TimeSpan.FromTicks((long)ticks);
    }

    private static bool IsNumberChar(char c) => char.IsAsciiDigit(c) || c == '.';

    /// <summary>
    /// Formats like Go's <c>time.Duration.String</c>: "1h0m0s", "1m30s", "1.5s", "250ms", "0s".
    /// Go counts in nanoseconds; a TimeSpan has a resolution of 100 ns, which is all that is kept.
    /// </summary>
    public static string Format(TimeSpan duration)
    {
        var negative = duration < TimeSpan.Zero;
        // Ticks are 100 ns. Unsigned arithmetic avoids overflow at TimeSpan.MinValue.
        var u = negative ? (ulong)-(duration.Ticks + 1) + 1 : (ulong)duration.Ticks;
        // Nanoseconds; spans beyond what Go can hold (about 584 years) are clamped.
        u = u > ulong.MaxValue / 100 ? ulong.MaxValue : u * 100;

        var buf = new char[40];
        var w = buf.Length;

        if (u < 1_000_000_000UL)
        {
            // Under one second Go switches to smaller units, like "1.2ms".
            if (u == 0) return "0s";
            int precision;
            buf[--w] = 's';
            if (u < 1_000UL)
            {
                precision = 0;
                buf[--w] = 'n';
            }
            else if (u < 1_000_000UL)
            {
                precision = 3;
                buf[--w] = 'µ'; // Go writes the micro sign
            }
            else
            {
                precision = 6;
                buf[--w] = 'm';
            }
            (w, u) = FormatFraction(buf, w, u, precision);
            w = FormatInteger(buf, w, u);
        }
        else
        {
            buf[--w] = 's';
            (w, u) = FormatFraction(buf, w, u, 9);
            // u is now whole seconds.
            w = FormatInteger(buf, w, u % 60);
            u /= 60;
            if (u > 0)
            {
                buf[--w] = 'm';
                w = FormatInteger(buf, w, u % 60);
                u /= 60;
                if (u > 0)
                {
                    buf[--w] = 'h';
                    w = FormatInteger(buf, w, u);
                }
            }
        }

        if (negative) buf[--w] = '-';
        return new string(buf, w, buf.Length - w);
    }

    /// <summary>Writes the fraction v / 10^precision before position w, without trailing zeros or a lone point.</summary>
    private static (int W, ulong V) FormatFraction(char[] buf, int w, ulong v, int precision)
    {
        var print = false;
        for (var i = 0; i < precision; i++)
        {
            var digit = v % 10;
            print = print || digit != 0;
            if (print) buf[--w] = (char)('0' + (int)digit);
            v /= 10;
        }
        if (print) buf[--w] = '.';
        return (w, v);
    }

    private static int FormatInteger(char[] buf, int w, ulong v)
    {
        if (v == 0)
        {
            buf[--w] = '0';
            return w;
        }
        while (v > 0)
        {
            buf[--w] = (char)('0' + (int)(v % 10));
            v /= 10;
        }
        return w;
    }
}
