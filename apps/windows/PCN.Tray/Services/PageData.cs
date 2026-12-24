using PCN.Core.Display;
using PCN.Core.LocalApi;
using PCN.Core.Models;

namespace PCN.Tray.Services;

/// <summary>
/// What the pages load beyond the live state: statistics, measurements and job lists. Answers are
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
            // Answers that went stale are dropped, so browsing many days does not keep them all.
            foreach (var old in cache.Where(e => DateTimeOffset.UtcNow - e.Value.At >= Fresh).Select(e => e.Key).ToList()) cache.Remove(old);
            if (cache.TryGetValue(key, out var entry) && DateTimeOffset.UtcNow - entry.At < Fresh && !entry.Value.IsFaulted && !entry.Value.IsCanceled)
                return (Task<T>)entry.Value;
            var task = load();
            cache[key] = (DateTimeOffset.UtcNow, task);
            return task;
        }
    }

    /// <summary>What each device did in a span of days.</summary>
    public Task<Stats> StatisticsAsync(StatisticsSpan span, DateTimeOffset now) =>
        Cached($"statistics:{span}{TimeZoneInfo.ConvertTime(now, Zone):yyyyMMdd}", () => Statistics.LoadAsync(query => Api.GetStatsAsync(query), span, now, Zone));

    public Task<DeviceMeasurements> MeasurementsAsync(string device, DeviceSpan span) =>
        Cached($"measured:{span}:{device}", () => Api.GetMeasurementsAsync(device, DevicePage.Hours(span), DevicePage.Values));

    public Task<IReadOnlyList<Job>> JobsAsync(JobQuery query) => Cached("jobs:" + query.ToPathAndQuery(), () => Api.GetJobsAsync(query));

    /// <summary>The most jobs <see cref="AllJobsSinceAsync"/> reads.</summary>
    public const int MostJobs = 10_000;

    /// <summary>Every job created since <paramref name="since"/> or ever, page by page, the newest <see cref="MostJobs"/> at most.</summary>
    public Task<IReadOnlyList<Job>> AllJobsSinceAsync(DateTimeOffset? since, int max = MostJobs) =>
        Cached("all:" + since?.ToUnixTimeSeconds(), async () =>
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
