using System.Text.Json;
using PCN.Core.LocalApi;
using PCN.Core.Models;

namespace PCN.Core.Presence;

/// <summary>One look at the signed-in user's session, taken by the platform (Win32 in the tray app).</summary>
public readonly record struct PresenceSample(bool Fullscreen, TimeSpan Idle);

/// <summary>Reads the session. The tray app implements it with SHQueryUserNotificationState and GetLastInputInfo.</summary>
public interface IPresenceSource
{
    PresenceSample Sample();
}

/// <summary>Values of the Win32 <c>QUERY_USER_NOTIFICATION_STATE</c> enumeration.</summary>
public enum UserNotificationState
{
    NotPresent = 1,
    Busy = 2,
    RunningD3DFullScreen = 3,
    PresentationMode = 4,
    AcceptsNotifications = 5,
    QuietTime = 6,
    App = 7,
}

/// <summary>The arithmetic behind the Win32 readings, kept here so it can be tested anywhere.</summary>
public static class PresenceMath
{
    /// <summary>
    /// A full-screen Direct3D program (usually a game), presentation mode, or another full-screen
    /// program that suppresses notifications.
    /// </summary>
    public static bool IsFullscreen(UserNotificationState state) =>
        state is UserNotificationState.RunningD3DFullScreen or UserNotificationState.PresentationMode or UserNotificationState.Busy;

    /// <summary>
    /// Time since the last input, from two 32-bit millisecond tick counts (GetTickCount and
    /// LASTINPUTINFO.dwTime). Unsigned subtraction handles the wrap after 49.7 days. A difference
    /// above 2^31 ms can only come from reading the two values in the wrong order around an
    /// input, so it counts as "just now".
    /// </summary>
    public static TimeSpan IdleFromTicks(uint nowTicks, uint lastInputTicks)
    {
        var ms = unchecked(nowTicks - lastInputTicks);
        return ms > int.MaxValue ? TimeSpan.Zero : TimeSpan.FromMilliseconds(ms);
    }
}

/// <summary>The body of <c>POST /v1/local/presence</c>: <c>{"fullscreen": bool, "idle": "1m30s"}</c>.</summary>
public sealed record PresenceReport(bool Fullscreen, TimeSpan Idle)
{
    /// <summary>Idle time is sent in whole seconds; the agent needs no more than that.</summary>
    public static PresenceReport From(PresenceSample sample)
    {
        var seconds = Math.Max(0, Math.Floor(sample.Idle.TotalSeconds));
        return new PresenceReport(sample.Fullscreen, TimeSpan.FromSeconds(seconds));
    }

    public byte[] ToJsonUtf8()
    {
        using var stream = new MemoryStream();
        using (var writer = new Utf8JsonWriter(stream))
        {
            writer.WriteStartObject();
            writer.WriteBoolean("fullscreen", Fullscreen);
            writer.WriteString("idle", GoDuration.Format(Idle));
            writer.WriteEndObject();
        }
        return stream.ToArray();
    }
}

/// <summary>
/// Tells the agent every 20 seconds, while it is reachable, whether a full-screen program is in
/// front and how long the user has been idle. The agent counts a report for a minute; it stops
/// new jobs while a game runs and never shuts down a PC someone uses (see docs/power.md).
/// </summary>
public sealed class PresenceReporter
{
    public static readonly TimeSpan Interval = TimeSpan.FromSeconds(20);

    private readonly IBackend backend;
    private readonly IPresenceSource source;
    private readonly Func<bool> isAgentReachable;
    private readonly TimeProvider time;

    public PresenceReporter(IBackend backend, IPresenceSource source, Func<bool> isAgentReachable, TimeProvider? time = null)
    {
        this.backend = backend;
        this.source = source;
        this.isAgentReachable = isAgentReachable;
        this.time = time ?? TimeProvider.System;
    }

    /// <summary>Reports until cancelled. Failures are expected while the agent restarts and are not retried early.</summary>
    public async Task RunAsync(CancellationToken cancellationToken)
    {
        while (!cancellationToken.IsCancellationRequested)
        {
            await ReportOnceAsync(cancellationToken).ConfigureAwait(false);
            try
            {
                await Task.Delay(Interval, time, cancellationToken).ConfigureAwait(false);
            }
            catch (OperationCanceledException)
            {
                return;
            }
        }
    }

    /// <summary>Sends one report if the agent is reachable. Returns true when the agent accepted it.</summary>
    public async Task<bool> ReportOnceAsync(CancellationToken cancellationToken = default)
    {
        if (!isAgentReachable()) return false;
        PresenceReport report;
        try
        {
            report = PresenceReport.From(source.Sample());
        }
        catch (Exception e) when (e is not OperationCanceledException)
        {
            // A platform call that fails once must not stop the reports.
            return false;
        }
        try
        {
            await backend.ReportPresenceAsync(report, cancellationToken).ConfigureAwait(false);
            return true;
        }
        catch (BackendException)
        {
            return false;
        }
    }
}
