using PCN.Core.Models;

namespace PCN.Core.LocalApi;

/// <summary>
/// What the window asks the local agent for on top of the live state of <see cref="IBackend"/>:
/// history, statistics, measurements, logs, where waiting jobs run, and the settings of this PC and of devices.
/// </summary>
public interface IWindowApi : IDeviceAdmin
{
    Task<IReadOnlyList<Job>> GetJobsAsync(JobQuery query, CancellationToken cancellationToken = default);
    Task<Stats> GetStatsAsync(StatsQuery query, CancellationToken cancellationToken = default);

    /// <summary>
    /// What a device measured over the last hours; <paramref name="values"/> names what the points
    /// hold. Throws <see cref="BackendErrorKind.Unavailable"/> when the agent is too old to pass it on.
    /// </summary>
    Task<DeviceMeasurements> GetMeasurementsAsync(string device, int hours, IReadOnlyList<string> values, CancellationToken cancellationToken = default);

    /// <summary>The log from <paramref name="offset"/> (in bytes) as far as it is written now.</summary>
    Task<LogChunk> GetLogAsync(string job, long offset, CancellationToken cancellationToken = default);

    /// <summary>The log from <paramref name="offset"/> as it is written, until the job ends.</summary>
    IAsyncEnumerable<string> FollowLogAsync(string job, long offset, CancellationToken cancellationToken = default);

    Task CancelJobAsync(string job, CancellationToken cancellationToken = default);

    /// <summary>
    /// Says where and when a waiting job runs; <see cref="Placement.None"/> leaves it to the hub again.
    /// A refusal throws with what is in the way in <see cref="BackendException.Reason"/>.
    /// </summary>
    Task PlaceAsync(string job, Placement placement, CancellationToken cancellationToken = default);

    /// <summary>Keeps a device computing until a time, whatever pauses it meanwhile.</summary>
    Task ExtendAsync(string device, DateTimeOffset until, CancellationToken cancellationToken = default);

    /// <summary>Ends the exception now: the pause it held back takes over.</summary>
    Task EndExtensionAsync(string device, CancellationToken cancellationToken = default);

    Task<LocalSettings> GetSettingsAsync(CancellationToken cancellationToken = default);

    /// <summary>Changes all fields or none; a refusal throws with a message per field in <see cref="BackendException.Fields"/>.</summary>
    Task<LocalSettings> PutSettingsAsync(LocalSettingsUpdate update, CancellationToken cancellationToken = default);

    /// <summary>Empties the cache and returns the bytes freed; throws with code <c>busy</c> while a job runs.</summary>
    Task<long> ClearCacheAsync(CancellationToken cancellationToken = default);

    Task SetAutoWakeAsync(string device, bool auto, CancellationToken cancellationToken = default);
}
