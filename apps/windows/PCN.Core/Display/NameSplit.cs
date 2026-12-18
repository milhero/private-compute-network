namespace PCN.Core.Display;

/// <summary>
/// How a name and a quieter detail beside it (a job and its project) share one line. The name
/// comes first; when both do not fit, the detail keeps up to a third of the width.
/// </summary>
public static class NameSplit
{
    public static (double Name, double Detail) Of(double width, double name, double detail, double spacing)
    {
        var gap = detail > 0 ? spacing : 0;
        if (double.IsInfinity(width) || name + gap + detail <= width) return (name, detail);
        var room = Math.Max(0, width - gap);
        var kept = Math.Min(detail, Math.Max(room / 3, room - name));
        return (room - kept, kept);
    }
}
