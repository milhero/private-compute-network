using System.Collections.Concurrent;
using System.Net;
using System.Runtime.CompilerServices;
using System.Text;
using System.Xml.Linq;
using Microsoft.Extensions.Time.Testing;
using PCN.Core.Display;
using PCN.Core.LocalApi;
using PCN.Core.Models;
using PCN.Core.Presence;
using PCN.Core.Wire;

namespace PCN.Core.Tests;

/// <summary>The JSON and SSE samples in Fixtures/, copied next to the test assembly.</summary>
internal static class Fixture
{
    public static string PathOf(string name) => System.IO.Path.Combine(AppContext.BaseDirectory, "Fixtures", name);
    public static byte[] Bytes(string name) => File.ReadAllBytes(PathOf(name));
    public static string Text(string name) => File.ReadAllText(PathOf(name));

    public static IReadOnlyList<Device> Devices() => WireFormat.ParseDevices(Bytes("devices.json"));
    public static IReadOnlyList<Job> Jobs() => WireFormat.ParseJobs(Bytes("jobs.json"));
    public static LocalStatus Status() => WireFormat.ParseLocalStatus(Bytes("local-status.json"));
    public static LocalStatus IdleStatus() => WireFormat.ParseLocalStatus(Bytes("local-status-idle.json"));

    public static Device Device(string name) => Devices().Single(d => d.Name == name);
    public static Job Job(string id) => Jobs().Single(j => j.Id == id);

    /// <summary>The moment the fixtures were taken: a few seconds after the last event.</summary>
    public static readonly DateTimeOffset Now = new(2026, 12, 17, 21, 18, 10, TimeSpan.Zero);
}

/// <summary>The real strings of the tray app, read from its .resw files.</summary>
internal sealed class ReswStrings : IStrings
{
    private readonly Dictionary<string, string> values;

    public ReswStrings(string language)
    {
        Language = language;
        values = Read(System.IO.Path.Combine(AppContext.BaseDirectory, "Strings", language, "Resources.resw"));
    }

    public string Language { get; }
    public IReadOnlyDictionary<string, string> Values => values;

    public string Get(string key) => values.TryGetValue(key, out var value) ? value : key;

    public static Dictionary<string, string> Read(string path) =>
        XDocument.Load(path).Root!.Elements("data")
            .ToDictionary(d => (string)d.Attribute("name")!, d => (string)d.Element("value")!);
}

/// <summary>A temporary folder, removed when disposed.</summary>
internal sealed class TempDir : IDisposable
{
    public TempDir()
    {
        Path = System.IO.Path.Combine(System.IO.Path.GetTempPath(), "pcn-tests-" + Guid.NewGuid().ToString("N"));
        Directory.CreateDirectory(Path);
    }

    public string Path { get; }

    public string File(string name) => System.IO.Path.Combine(Path, name);

    /// <summary>Writes local-api.json and returns its path.</summary>
    public string WriteConfig(string url, string token)
    {
        var path = File(LocalApiConfig.FileName);
        System.IO.File.WriteAllText(path, $$"""{"url": "{{url}}", "token": "{{token}}"}""");
        return path;
    }

    public void Dispose()
    {
        try
        {
            Directory.Delete(Path, recursive: true);
        }
        catch (IOException)
        {
        }
    }
}

/// <summary>Answers HTTP requests from a function and records them, so the client can be tested without a socket.</summary>
internal sealed class StubHandler(Func<HttpRequestMessage, CancellationToken, Task<HttpResponseMessage>> respond) : HttpMessageHandler
{
    public List<RecordedRequest> Requests { get; } = [];

    public StubHandler(Func<HttpRequestMessage, HttpResponseMessage> respond)
        : this((request, _) => Task.FromResult(respond(request)))
    {
    }

    protected override async Task<HttpResponseMessage> SendAsync(HttpRequestMessage request, CancellationToken cancellationToken)
    {
        var body = request.Content is null ? null : await request.Content.ReadAsStringAsync(cancellationToken);
        lock (Requests)
        {
            Requests.Add(new RecordedRequest(request.Method, request.RequestUri!, request.Headers.Authorization?.ToString(), body));
        }
        return await respond(request, cancellationToken);
    }

    public static HttpResponseMessage Json(string json, HttpStatusCode status = HttpStatusCode.OK) =>
        new(status) { Content = new StringContent(json, Encoding.UTF8, "application/json") };

    public static HttpResponseMessage Status(HttpStatusCode status) => new(status) { Content = new ByteArrayContent([]) };
}

internal sealed record RecordedRequest(HttpMethod Method, Uri Uri, string? Authorization, string? Body);

/// <summary>A scriptable backend for the model tests.</summary>
internal sealed class FakeBackend : IBackend
{
    public Func<LocalStatus> Status { get; set; } = () => throw BackendException.NotConfigured(ConfigProblem.Missing);
    public Func<IReadOnlyList<Device>> Devices { get; set; } = () => [];
    public Func<IReadOnlyList<Job>> Jobs { get; set; } = () => [];
    public Func<string, PauseMode, Task<Device?>> Pause { get; set; } = (_, _) => Task.FromResult<Device?>(null);
    public Func<string, Task> Wake { get; set; } = _ => Task.CompletedTask;
    public Func<PresenceReport, Task> Presence { get; set; } = _ => Task.CompletedTask;

    /// <summary>Each call opens one live stream; by default the agent is not reachable.</summary>
    public Func<CancellationToken, IAsyncEnumerable<LiveUpdate>> Live { get; set; } = _ => Unreachable();

    public int StatusCalls;
    public int DeviceCalls;
    public int JobCalls;
    public int LiveCalls;
    public List<(string Device, PauseMode Mode)> PauseCalls { get; } = [];
    public List<string> WakeCalls { get; } = [];
    public List<PresenceReport> PresenceCalls { get; } = [];

    public Task<LocalStatus> GetStatusAsync(CancellationToken cancellationToken = default)
    {
        Interlocked.Increment(ref StatusCalls);
        return Task.FromResult(Status());
    }

    public Task<IReadOnlyList<Device>> GetDevicesAsync(CancellationToken cancellationToken = default)
    {
        Interlocked.Increment(ref DeviceCalls);
        return Task.FromResult(Devices());
    }

    public Task<IReadOnlyList<Job>> GetJobsAsync(CancellationToken cancellationToken = default)
    {
        Interlocked.Increment(ref JobCalls);
        return Task.FromResult(Jobs());
    }

    public IAsyncEnumerable<LiveUpdate> GetLiveUpdatesAsync(CancellationToken cancellationToken = default)
    {
        Interlocked.Increment(ref LiveCalls);
        return Live(cancellationToken);
    }

    public Task<Device?> SetPauseAsync(string device, PauseMode mode, CancellationToken cancellationToken = default)
    {
        PauseCalls.Add((device, mode));
        return Pause(device, mode);
    }

    public Task WakeAsync(string device, CancellationToken cancellationToken = default)
    {
        WakeCalls.Add(device);
        return Wake(device);
    }

    public Task ReportPresenceAsync(PresenceReport report, CancellationToken cancellationToken = default)
    {
        PresenceCalls.Add(report);
        return Presence(report);
    }

    public static async IAsyncEnumerable<LiveUpdate> Unreachable()
    {
        await Task.Yield();
        throw new BackendException(BackendErrorKind.AgentUnreachable, "No agent.");
#pragma warning disable CS0162 // An iterator needs a yield somewhere.
        yield break;
#pragma warning restore CS0162
    }

    /// <summary>A stream that opens, sends the given events (once released), then stays open until cancelled.</summary>
    public static async IAsyncEnumerable<LiveUpdate> Stream(IEnumerable<HubEvent> events,
        [EnumeratorCancellation] CancellationToken cancellationToken = default, Task? release = null)
    {
        yield return LiveUpdate.Opened;
        if (release is not null) await release.WaitAsync(cancellationToken);
        foreach (var e in events) yield return new LiveUpdate(e);
        await Task.Delay(Timeout.Infinite, cancellationToken);
    }
}

/// <summary>
/// A clock the test moves. It counts the delays that have begun: moving it before a delay has begun does not end that delay.
/// </summary>
internal sealed class TestClock(DateTimeOffset now) : FakeTimeProvider(now)
{
    private readonly ConcurrentQueue<TimeSpan> delays = new();

    public int Delays(int seconds) => delays.Count(d => d == TimeSpan.FromSeconds(seconds));

    public override ITimer CreateTimer(TimerCallback callback, object? state, TimeSpan dueTime, TimeSpan period)
    {
        var timer = base.CreateTimer(callback, state, dueTime, period);
        delays.Enqueue(dueTime);
        return timer;
    }
}

internal static class Wait
{
    /// <summary>Polls until the condition holds; for the few tests that run the model's background loops.</summary>
    public static async Task Until(Func<bool> condition, int timeoutMs = 5000)
    {
        var deadline = DateTime.UtcNow.AddMilliseconds(timeoutMs);
        while (!condition())
        {
            if (DateTime.UtcNow > deadline) throw new TimeoutException("The condition did not become true in time.");
            await Task.Delay(10);
        }
    }
}
