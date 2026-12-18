using PCN.Core.Models;
using PCN.Core.Presence;

namespace PCN.Core.LocalApi;

/// <summary>
/// Where the app gets its data from. Methods throw <see cref="BackendException"/>, or
/// <see cref="OperationCanceledException"/> when the caller cancelled.
/// </summary>
public interface IBackend
{
    Task<LocalStatus> GetStatusAsync(CancellationToken cancellationToken = default);
    Task<IReadOnlyList<Device>> GetDevicesAsync(CancellationToken cancellationToken = default);
    Task<IReadOnlyList<Job>> GetJobsAsync(CancellationToken cancellationToken = default);

    /// <summary>
    /// Opens the live stream. It first yields <see cref="LiveUpdate.Opened"/> once the connection
    /// stands, then events, and ends or throws when it drops.
    /// </summary>
    IAsyncEnumerable<LiveUpdate> GetLiveUpdatesAsync(CancellationToken cancellationToken = default);

    /// <summary>Pauses or resumes a device. Returns the updated device when the hub sent it back.</summary>
    Task<Device?> SetPauseAsync(string device, PauseMode mode, CancellationToken cancellationToken = default);

    /// <summary>Asks the hub to wake a sleeping device (Wake-on-LAN).</summary>
    Task WakeAsync(string device, CancellationToken cancellationToken = default);

    /// <summary>Tells the agent about the signed-in user's session (<c>POST /v1/local/presence</c>).</summary>
    Task ReportPresenceAsync(PresenceReport report, CancellationToken cancellationToken = default);
}

/// <summary>An item of the live stream: either "the stream is open" or an event.</summary>
public sealed record LiveUpdate(HubEvent? Event)
{
    public static readonly LiveUpdate Opened = new((HubEvent?)null);

    public bool IsOpened => Event is null;
}
