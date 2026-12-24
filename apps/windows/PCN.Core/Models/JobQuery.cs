using System.Globalization;

namespace PCN.Core.Models;

/// <summary>Which jobs <c>GET /v1/jobs</c> returns: newest first, filtered, a page at a time.</summary>
public sealed record JobQuery
{
    /// <summary>Only jobs in one of these states; empty for all.</summary>
    public IReadOnlyList<JobState> States { get; init; } = [];
    public string? Project { get; init; }
    public string? Device { get; init; }
    /// <summary>Jobs created at or after this time.</summary>
    public DateTimeOffset? Since { get; init; }
    /// <summary>Jobs created before this time.</summary>
    public DateTimeOffset? Until { get; init; }
    /// <summary>The last job of the previous page; the page continues after it.</summary>
    public string? Before { get; init; }
    public int? Limit { get; init; }

    public string ToPathAndQuery()
    {
        var parts = new List<string>();
        void Add(string name, string? value)
        {
            if (!string.IsNullOrEmpty(value)) parts.Add(name + "=" + Uri.EscapeDataString(value));
        }
        // Commas stay as they are: the hub splits the list at them.
        if (States.Count > 0) parts.Add("state=" + string.Join(",", States.Select(s => s.ToWire())));
        Add("project", Project);
        Add("device", Device);
        Add("since", Utc(Since));
        Add("until", Utc(Until));
        Add("before", Before);
        Add("limit", Limit?.ToString(CultureInfo.InvariantCulture));
        return parts.Count == 0 ? "/v1/jobs" : "/v1/jobs?" + string.Join("&", parts);
    }

    internal static string? Utc(DateTimeOffset? time) =>
        time?.UtcDateTime.ToString("yyyy-MM-dd'T'HH:mm:ss'Z'", CultureInfo.InvariantCulture);
}

/// <summary>A piece of a job's log and the offset to ask for next.</summary>
public sealed record LogChunk(string Text, long Next);
