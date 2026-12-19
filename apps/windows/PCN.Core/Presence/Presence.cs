using System.Text.Json;
using PCN.Core.LocalApi;
using PCN.Core.Models;

namespace PCN.Core.Presence;

/// <summary>
/// One look at the signed-in user's session, taken by the platform (Win32 in the tray app).
/// <see cref="Cpu"/> and <see cref="Memory"/> are null where the platform cannot read them.
/// </summary>
public readonly record struct PresenceSample(bool Fullscreen, TimeSpan Idle, CpuTimes? Cpu = null, HostMemory? Memory = null);

/// <summary>The PC's physical memory in bytes. The agent inside WSL sees only WSL's share of it.</summary>
public readonly record struct HostMemory(long Free, long Total);

/// <summary>
/// Processor time since boot, summed over all cores, as GetSystemTimes reports it: kernel time
/// includes idle time. Units do not matter, only differences between two readings.
/// </summary>
public readonly record struct CpuTimes(ulong Idle, ulong Kernel, ulong User);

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

    /// <summary>
    /// How busy the whole machine was between two readings, 0 to 100, rounded to a tenth; null
    /// without an earlier reading or when no time passed (or the counters went backwards).
    /// </summary>
    public static double? CpuPercent(CpuTimes? before, CpuTimes after)
    {
        if (before is not { } b || after.Kernel < b.Kernel || after.User < b.User || after.Idle < b.Idle) return null;
        var total = (after.Kernel - b.Kernel) + (after.User - b.User);
        if (total == 0) return null;
        var idle = Math.Min(after.Idle - b.Idle, total);
        return Math.Round(100.0 * (total - idle) / total, 1);
    }
}

/// <summary>
/// The body of <c>POST /v1/local/presence</c>:
/// <c>{"fullscreen": bool, "idle": "1m30s", "host_cpu_percent": 42.5,
/// "host_mem_free": 17179869184, "host_mem_total": 34359738368}</c>. The machine's load is left out
/// until two readings exist.
/// </summary>
public sealed record PresenceReport(bool Fullscreen, TimeSpan Idle, double? HostCpuPercent = null, HostMemory? Memory = null)
{
    /// <summary>Idle time is sent in whole seconds; the agent needs no more than that.</summary>
    public static PresenceReport From(PresenceSample sample, CpuTimes? before = null)
    {
        var seconds = Math.Max(0, Math.Floor(sample.Idle.TotalSeconds));
        return new PresenceReport(sample.Fullscreen, TimeSpan.FromSeconds(seconds),
            sample.Cpu is { } cpu ? PresenceMath.CpuPercent(before, cpu) : null, sample.Memory);
    }

    public byte[] ToJsonUtf8()
    {
        using var stream = new MemoryStream();
        using (var writer = new Utf8JsonWriter(stream))
        {
            writer.WriteStartObject();
            writer.WriteBoolean("fullscreen", Fullscreen);
            writer.WriteString("idle", GoDuration.Format(Idle));
            if (HostCpuPercent is { } cpu) writer.WriteNumber("host_cpu_percent", cpu);
            if (Memory is { } memory)
            {
                writer.WriteNumber("host_mem_free", memory.Free);
                writer.WriteNumber("host_mem_total", memory.Total);
            }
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
    private CpuTimes? lastCpu;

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
            var sample = source.Sample();
            report = PresenceReport.From(sample, lastCpu);
            // The next load covers the time from this reading on, sent or not.
            lastCpu = sample.Cpu;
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
