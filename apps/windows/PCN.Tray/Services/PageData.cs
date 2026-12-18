using PCN.Core.Display;
using PCN.Core.LocalApi;
using PCN.Core.Models;

namespace PCN.Tray.Services;

/// <summary>
/// What the pages load beyond the live state: statistics, load curves and job lists. Answers are
/// kept for half a minute, so switching pages does not ask the hub again; a finished job or a
/// changed device clears them.
/// </summary>
internal sealed class PageData(IWindowApi api, TimeZoneInfo zone)
{
    private static readonly TimeSpan Fresh = TimeSpan.FromSeconds(30);
    private readonly Dictionary<string, (DateTimeOffset At, Task Value)> cache = [];

    public TimeZoneInfo Zone { get; } = zone;
    public IWindowApi Api { get; } = api;

    /// <summary>Forgets every answer; the next request asks the hub.</summary>
    public void Invalidate()
    {
        lock (cache) cache.Clear();
    }

    private Task<T> Cached<T>(string key, Func<Task<T>> load)
    {
        lock (cache)
        {
            if (cache.TryGetValue(key, out var entry) && DateTimeOffset.UtcNow - entry.At < Fresh && !entry.Value.IsFaulted && !entry.Value.IsCanceled)
                return (Task<T>)entry.Value;
            var task = load();
            cache[key] = (DateTimeOffset.UtcNow, task);
            return task;
        }
    }

    /// <summary>The period's statistics by device, and those of the same stretch of the period before.</summary>
    public async Task<(Stats Current, Stats Previous)> StatsAsync(Period period, DateTimeOffset now)
    {
        var range = PeriodRange.For(period, now, Zone);
        var current = Cached("stats:" + period + range.From.ToUnixTimeSeconds(), () => Api.GetStatsAsync(range.Current(Zone)));
        var previous = Cached("prev:" + period + range.From.ToUnixTimeSeconds(), () => Api.GetStatsAsync(range.Previous(Zone)));
        return (await current, await previous);
    }

    public Task<LoadHistory> LoadAsync() => Cached("load", () => Api.GetLoadAsync(Sidebar.CurveMinutes));

    public Task<IReadOnlyList<Job>> JobsAsync(JobQuery query) => Cached("jobs:" + query.ToPathAndQuery(), () => Api.GetJobsAsync(query));

    /// <summary>Every job created since <paramref name="since"/>, page by page up to <paramref name="max"/>.</summary>
    public Task<IReadOnlyList<Job>> AllJobsSinceAsync(DateTimeOffset since, int max = 3000) =>
        Cached("all:" + since.ToUnixTimeSeconds(), async () =>
        {
            var all = new List<Job>();
            string? before = null;
            while (all.Count < max)
            {
                var page = await Api.GetJobsAsync(new JobQuery { Since = since, Before = before, Limit = 1000 });
                all.AddRange(page);
                if (page.Count < 1000) break;
                before = page[^1].Id;
            }
            return (IReadOnlyList<Job>)all;
        });
}
