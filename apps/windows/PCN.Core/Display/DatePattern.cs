using System.Globalization;
using System.Text;

namespace PCN.Core.Display;

/// <summary>
/// Turns a culture's short date pattern ("dd.MM.yyyy", "M/d/yyyy") into the pattern the Windows
/// date picker understands, so the picker shows dates like the rest of the window.
/// </summary>
public static class DatePattern
{
    public static string ForPicker(CultureInfo culture) => ForPicker(culture.DateTimeFormat.ShortDatePattern);

    public static string ForPicker(string pattern)
    {
        var result = new StringBuilder();
        for (var i = 0; i < pattern.Length;)
        {
            var c = pattern[i];
            var run = 1;
            while (i + run < pattern.Length && pattern[i + run] == c) run++;
            result.Append(c switch
            {
                'd' when run <= 2 => run == 2 ? "{day.integer(2)}" : "{day.integer}",
                'M' when run <= 2 => run == 2 ? "{month.integer(2)}" : "{month.integer}",
                'y' => run <= 2 ? "{year.abbreviated}" : "{year.full}",
                _ => new string(c, run),
            });
            i += run;
        }
        return result.ToString();
    }
}
