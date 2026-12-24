using System.Net.Http.Headers;
using System.Runtime.CompilerServices;
using System.Text;
using System.Text.Json.Nodes;
using PCN.Core.Models;
using PCN.Core.Presence;
using PCN.Core.Wire;

namespace PCN.Core.LocalApi;

public sealed record LocalApiClientOptions
{
    /// <summary>How long an ordinary request may take before the agent counts as not answering.</summary>
    public TimeSpan RequestTimeout { get; init; } = TimeSpan.FromSeconds(8);

    /// <summary>
    /// How long the live stream may stay silent. The hub sends a keep-alive every 15 s, and the
    /// agent passes the response headers on only with the first bytes, so this also bounds opening.
    /// </summary>
    public TimeSpan StreamIdleTimeout { get; init; } = TimeSpan.FromSeconds(60);
}

/// <summary>
/// Talks to the local pcn-agent over loopback HTTP with the bearer token from local-api.json. The
/// app never talks to the hub directly and never handles certificates; the agent forwards hub
/// routes with its own certificate.
/// <para>
/// The file is read once and kept. The agent writes a new token (and maybe a new port) whenever
/// it restarts, so after a 401 or a failed connection the file is read again, and the request is
/// sent once more if the file changed.
/// </para>
/// </summary>
public sealed class LocalApiClient : IBackend, IWindowApi, IDisposable
{
    private readonly HttpClient http;
    private readonly LocalApiClientOptions options;
    private readonly Lock gate = new();
    private LocalApiConfig? config;
    private bool stale = true;

    public LocalApiClient(string? configFile = null, HttpMessageHandler? handler = null, LocalApiClientOptions? options = null)
    {
        ConfigFile = configFile ?? LocalApiConfig.DefaultFile();
        this.options = options ?? new LocalApiClientOptions();
        handler ??= new SocketsHttpHandler
        {
            // Loopback traffic must never go through a system proxy.
            UseProxy = false,
            UseCookies = false,
            AllowAutoRedirect = false,
            ConnectTimeout = TimeSpan.FromSeconds(3),
            PooledConnectionIdleTimeout = TimeSpan.FromSeconds(30),
        };
        http = new HttpClient(handler, disposeHandler: true)
        {
            Timeout = Timeout.InfiniteTimeSpan,
            MaxResponseContentBufferSize = 16 * 1024 * 1024,
        };
    }

    public string ConfigFile { get; }

    // MARK: Routes

    public async Task<LocalStatus> GetStatusAsync(CancellationToken cancellationToken = default) =>
        Decode(await SendAsync(HttpMethod.Get, "/v1/local/status", null, cancellationToken).ConfigureAwait(false),
            WireFormat.ParseLocalStatus);

    public async Task<IReadOnlyList<Device>> GetDevicesAsync(CancellationToken cancellationToken = default) =>
        Decode(await SendAsync(HttpMethod.Get, "/v1/devices", null, cancellationToken).ConfigureAwait(false),
            WireFormat.ParseDevices);

    /// <summary>
    /// The jobs the app shows live: the newest ones, which "recent" and the notifications need,
    /// and every open one, however long the queue is.
    /// </summary>
    public async Task<IReadOnlyList<Job>> GetJobsAsync(CancellationToken cancellationToken = default)
    {
        var newest = Decode(await SendAsync(HttpMethod.Get, "/v1/jobs?limit=100", null, cancellationToken).ConfigureAwait(false),
            WireFormat.ParseJobs);
        var open = Decode(await SendAsync(HttpMethod.Get, "/v1/jobs?state=queued,assigned,running&limit=1000", null, cancellationToken)
            .ConfigureAwait(false), WireFormat.ParseJobs);
        var ids = open.Select(j => j.Id).ToHashSet();
        return [.. open, .. newest.Where(j => !ids.Contains(j.Id))];
    }

    public async Task<Device?> SetPauseAsync(string device, PauseMode mode, CancellationToken cancellationToken = default)
    {
        var body = Encoding.UTF8.GetBytes($$"""{"mode":"{{mode.ToWire()}}"}""");
        var data = await SendAsync(HttpMethod.Post, $"/v1/devices/{EscapeSegment(device)}/pause", body, cancellationToken)
            .ConfigureAwait(false);
        return WireFormat.TryParseDevice(data);
    }

    public async Task WakeAsync(string device, CancellationToken cancellationToken = default) =>
        await SendAsync(HttpMethod.Post, $"/v1/devices/{EscapeSegment(device)}/wake", null, cancellationToken)
            .ConfigureAwait(false);

    public async Task ReportPresenceAsync(PresenceReport report, CancellationToken cancellationToken = default) =>
        await SendAsync(HttpMethod.Post, "/v1/local/presence", report.ToJsonUtf8(), cancellationToken)
            .ConfigureAwait(false);

    // MARK: Window routes

    public async Task<IReadOnlyList<Job>> GetJobsAsync(JobQuery query, CancellationToken cancellationToken = default) =>
        Decode(await SendAsync(HttpMethod.Get, query.ToPathAndQuery(), null, cancellationToken).ConfigureAwait(false),
            WireFormat.ParseJobs);

    public async Task<Stats> GetStatsAsync(StatsQuery query, CancellationToken cancellationToken = default)
    {
        var path = "/v1/stats?from=" + Uri.EscapeDataString(JobQuery.Utc(query.From)!) +
            "&to=" + Uri.EscapeDataString(JobQuery.Utc(query.To)!) +
            "&bucket=" + (query.Bucket == StatsBucket.Hour ? "hour" : "day") +
            "&tz=" + Uri.EscapeDataString(query.TimeZone) +
            "&group=" + (query.Group == StatsGroup.Project ? "project" : "device");
        return Decode(await SendAsync(HttpMethod.Get, path, null, cancellationToken).ConfigureAwait(false), WireFormat.ParseStats);
    }

    public async Task<DeviceMeasurements> GetMeasurementsAsync(string device, int hours, IReadOnlyList<string> values, CancellationToken cancellationToken = default) =>
        Decode(await SendAsync(HttpMethod.Get, $"/v1/devices/{EscapeSegment(device)}/measurements?hours={hours}&values={string.Join(",", values)}", null, cancellationToken)
            .ConfigureAwait(false), WireFormat.ParseMeasurements);

    public async Task<LogChunk> GetLogAsync(string job, long offset, CancellationToken cancellationToken = default)
    {
        var data = await SendAsync(HttpMethod.Get, $"/v1/jobs/{EscapeSegment(job)}/logs?offset={offset}", null, cancellationToken)
            .ConfigureAwait(false);
        return new LogChunk(Encoding.UTF8.GetString(data), offset + data.Length);
    }

    public async IAsyncEnumerable<string> FollowLogAsync(string job, long offset, [EnumeratorCancellation] CancellationToken cancellationToken = default)
    {
        var current = CurrentConfig();
        using var request = CreateRequest(current, HttpMethod.Get, $"/v1/jobs/{EscapeSegment(job)}/logs?offset={offset}&follow=1");
        // A running job may print nothing for a long time; only the caller ends the stream early.
        using var response = await OpenStreamAsync(request, cancellationToken, cancellationToken).ConfigureAwait(false);
        await using var body = await Guard(() => response.Content.ReadAsStreamAsync(cancellationToken), cancellationToken)
            .ConfigureAwait(false);
        var decoder = Encoding.UTF8.GetDecoder();
        var bytes = new byte[8192];
        var chars = new char[Encoding.UTF8.GetMaxCharCount(bytes.Length)];
        while (true)
        {
            var read = await Guard(() => body.ReadAsync(bytes, cancellationToken).AsTask(), cancellationToken).ConfigureAwait(false);
            if (read == 0) yield break;
            // A character split across two reads is held back until its last byte arrives.
            var count = decoder.GetChars(bytes, 0, read, chars, 0, flush: false);
            if (count > 0) yield return new string(chars, 0, count);
        }
    }

    public async Task CancelJobAsync(string job, CancellationToken cancellationToken = default) =>
        await SendAsync(HttpMethod.Post, $"/v1/jobs/{EscapeSegment(job)}/cancel", null, cancellationToken).ConfigureAwait(false);

    public async Task PlaceAsync(string job, Placement placement, CancellationToken cancellationToken = default)
    {
        // What is not decided is left out; an empty object leaves the job to the hub again.
        var body = new JsonObject();
        if (placement.Device is { } device) body["device"] = device;
        if (placement.Force) body["force"] = true;
        if (placement.First) body["first"] = true;
        await SendAsync(HttpMethod.Put, $"/v1/jobs/{EscapeSegment(job)}/placement", Encoding.UTF8.GetBytes(body.ToJsonString()), cancellationToken)
            .ConfigureAwait(false);
    }

    public async Task ExtendAsync(string device, DateTimeOffset until, CancellationToken cancellationToken = default)
    {
        var body = Encoding.UTF8.GetBytes(new JsonObject { ["until"] = JobQuery.Utc(until) }.ToJsonString());
        await SendAsync(HttpMethod.Put, $"/v1/devices/{EscapeSegment(device)}/extension", body, cancellationToken).ConfigureAwait(false);
    }

    public async Task EndExtensionAsync(string device, CancellationToken cancellationToken = default) =>
        await SendAsync(HttpMethod.Delete, $"/v1/devices/{EscapeSegment(device)}/extension", null, cancellationToken).ConfigureAwait(false);

    public async Task<LocalSettings> GetSettingsAsync(CancellationToken cancellationToken = default) =>
        Decode(await SendAsync(HttpMethod.Get, "/v1/local/settings", null, cancellationToken).ConfigureAwait(false),
            WireFormat.ParseLocalSettings);

    public async Task<LocalSettings> PutSettingsAsync(LocalSettingsUpdate update, CancellationToken cancellationToken = default) =>
        Decode(await SendAsync(HttpMethod.Put, "/v1/local/settings", update.ToJsonUtf8(), cancellationToken).ConfigureAwait(false),
            WireFormat.ParseLocalSettings);

    public async Task<long> ClearCacheAsync(CancellationToken cancellationToken = default) =>
        Decode(await SendAsync(HttpMethod.Post, "/v1/local/cache/clear", null, cancellationToken).ConfigureAwait(false),
            WireFormat.ParseFreed);

    public async Task SetAutoWakeAsync(string device, bool auto, CancellationToken cancellationToken = default) =>
        await SendAsync(HttpMethod.Put, $"/v1/devices/{EscapeSegment(device)}/wake", Encoding.UTF8.GetBytes(auto ? """{"auto":true}""" : """{"auto":false}"""),
            cancellationToken).ConfigureAwait(false);

    // MARK: Devices of the network

    public async Task<Invitation> InviteAsync(IReadOnlyList<string> roles, CancellationToken cancellationToken = default)
    {
        var body = Encoding.UTF8.GetBytes(new JsonObject
        {
            ["roles"] = new JsonArray([.. roles.Select(r => JsonValue.Create(r))]),
        }.ToJsonString());
        return Decode(await SendAsync(HttpMethod.Post, "/v1/invitations", body, cancellationToken).ConfigureAwait(false),
            WireFormat.ParseInvitation);
    }

    public async Task<Invitation> GetInvitationAsync(string id, CancellationToken cancellationToken = default) =>
        Decode(await SendAsync(HttpMethod.Get, $"/v1/invitations/{EscapeSegment(id)}", null, cancellationToken).ConfigureAwait(false),
            WireFormat.ParseInvitation);

    public async Task<Invitation> ConfirmInvitationAsync(string id, string number, CancellationToken cancellationToken = default)
    {
        var body = Encoding.UTF8.GetBytes(new JsonObject { ["number"] = number }.ToJsonString());
        return Decode(await SendAsync(HttpMethod.Post, $"/v1/invitations/{EscapeSegment(id)}/confirm", body, cancellationToken)
            .ConfigureAwait(false), WireFormat.ParseInvitation);
    }

    public async Task WithdrawInvitationAsync(string id, CancellationToken cancellationToken = default) =>
        await SendAsync(HttpMethod.Delete, $"/v1/invitations/{EscapeSegment(id)}", null, cancellationToken).ConfigureAwait(false);

    public async Task RemoveDeviceAsync(string device, CancellationToken cancellationToken = default) =>
        await SendAsync(HttpMethod.Delete, $"/v1/devices/{EscapeSegment(device)}", null, cancellationToken).ConfigureAwait(false);

    // MARK: Live stream

    public async IAsyncEnumerable<LiveUpdate> GetLiveUpdatesAsync([EnumeratorCancellation] CancellationToken cancellationToken = default)
    {
        var current = CurrentConfig();
        using var watchdog = CancellationTokenSource.CreateLinkedTokenSource(cancellationToken);
        using var request = CreateRequest(current, HttpMethod.Get, "/v1/events");
        request.Headers.Accept.Clear();
        request.Headers.Accept.Add(new MediaTypeWithQualityHeaderValue("text/event-stream"));

        watchdog.CancelAfter(options.StreamIdleTimeout);
        using var response = await OpenStreamAsync(request, watchdog.Token, cancellationToken).ConfigureAwait(false);
        await using var body = await Guard(() => response.Content.ReadAsStreamAsync(watchdog.Token), cancellationToken)
            .ConfigureAwait(false);

        yield return LiveUpdate.Opened;

        var splitter = new LineSplitter();
        var parser = new SseParser();
        var buffer = new byte[8192];
        while (true)
        {
            watchdog.CancelAfter(options.StreamIdleTimeout);
            var read = await Guard(() => body.ReadAsync(buffer, watchdog.Token).AsTask(), cancellationToken)
                .ConfigureAwait(false);
            if (read == 0) yield break; // the agent closed the stream

            foreach (var line in splitter.Feed(buffer.AsSpan(0, read)))
            {
                if (parser.Feed(line) is not { } message) continue;
                // Messages that are not events, or that this version cannot read, are skipped.
                if (WireFormat.TryParseEvent(message.Data, message.Event) is { } hubEvent)
                    yield return new LiveUpdate(hubEvent);
            }
        }
    }

    private async Task<HttpResponseMessage> OpenStreamAsync(HttpRequestMessage request, CancellationToken token, CancellationToken caller)
    {
        var response = await Guard(() => http.SendAsync(request, HttpCompletionOption.ResponseHeadersRead, token), caller)
            .ConfigureAwait(false);
        if (response.IsSuccessStatusCode) return response;

        using (response)
        {
            byte[] body;
            try
            {
                body = await response.Content.ReadAsByteArrayAsync(token).ConfigureAwait(false);
            }
            catch (Exception e) when (e is HttpRequestException or IOException or OperationCanceledException && !caller.IsCancellationRequested)
            {
                body = [];
            }
            var error = BackendException.FromStatus((int)response.StatusCode, body);
            if (error.Kind == BackendErrorKind.Unauthorized) MarkStale();
            throw error;
        }
    }

    /// <summary>Runs a transport step and turns its failures into <see cref="BackendException"/>.</summary>
    private async Task<T> Guard<T>(Func<Task<T>> step, CancellationToken caller)
    {
        try
        {
            return await step().ConfigureAwait(false);
        }
        catch (OperationCanceledException) when (caller.IsCancellationRequested)
        {
            throw;
        }
        catch (OperationCanceledException e)
        {
            throw new BackendException(BackendErrorKind.AgentUnreachable, "The agent went quiet.", e);
        }
        catch (Exception e) when (e is HttpRequestException or IOException)
        {
            MarkStale();
            throw new BackendException(BackendErrorKind.AgentUnreachable, "Could not reach the agent.", e) { ConnectionFailed = true };
        }
    }

    // MARK: Requests

    private async Task<byte[]> SendAsync(HttpMethod method, string pathAndQuery, byte[]? body, CancellationToken cancellationToken)
    {
        var used = CurrentConfig();
        try
        {
            return await SendOnceAsync(used, method, pathAndQuery, body, cancellationToken).ConfigureAwait(false);
        }
        catch (BackendException e) when (e.Kind == BackendErrorKind.Unauthorized || e is { Kind: BackendErrorKind.AgentUnreachable, ConnectionFailed: true })
        {
            // The agent may have restarted with a new token or port: read the file again.
            MarkStale();
            var fresh = CurrentConfig();
            if (fresh == used) throw;
            return await SendOnceAsync(fresh, method, pathAndQuery, body, cancellationToken).ConfigureAwait(false);
        }
    }

    private async Task<byte[]> SendOnceAsync(LocalApiConfig current, HttpMethod method, string pathAndQuery, byte[]? body, CancellationToken cancellationToken)
    {
        using var request = CreateRequest(current, method, pathAndQuery);
        if (body is not null)
        {
            request.Content = new ByteArrayContent(body);
            request.Content.Headers.ContentType = new MediaTypeHeaderValue("application/json");
        }
        using var timeout = CancellationTokenSource.CreateLinkedTokenSource(cancellationToken);
        timeout.CancelAfter(options.RequestTimeout);

        using var response = await Guard(() => http.SendAsync(request, HttpCompletionOption.ResponseContentRead, timeout.Token), cancellationToken)
            .ConfigureAwait(false);
        var data = await Guard(() => response.Content.ReadAsByteArrayAsync(timeout.Token), cancellationToken)
            .ConfigureAwait(false);
        if (!response.IsSuccessStatusCode) throw BackendException.FromStatus((int)response.StatusCode, data);
        return data;
    }

    private static T Decode<T>(byte[] data, Func<ReadOnlyMemory<byte>, T> parse)
    {
        try
        {
            return parse(data);
        }
        catch (FormatException e)
        {
            throw new BackendException(BackendErrorKind.InvalidResponse, "The agent sent an answer this app does not understand.", e);
        }
    }

    internal static HttpRequestMessage CreateRequest(LocalApiConfig current, HttpMethod method, string pathAndQuery)
    {
        var request = new HttpRequestMessage(method, BuildUri(current.Url, pathAndQuery));
        request.Headers.Authorization = new AuthenticationHeaderValue("Bearer", current.Token);
        request.Headers.Accept.Add(new MediaTypeWithQualityHeaderValue("application/json"));
        return request;
    }

    /// <summary>Appends a route to the configured URL, keeping a path prefix if the URL has one.</summary>
    internal static Uri BuildUri(Uri baseUrl, string pathAndQuery) =>
        new(baseUrl.GetLeftPart(UriPartial.Authority) + baseUrl.AbsolutePath.TrimEnd('/') + pathAndQuery);

    /// <summary>Percent-encodes a device name for use as one path segment.</summary>
    internal static string EscapeSegment(string segment) => Uri.EscapeDataString(segment);

    // MARK: Config file

    /// <summary>The config in use; reads the file when there is none yet or the last one went stale.</summary>
    internal LocalApiConfig CurrentConfig()
    {
        lock (gate)
        {
            if (!stale && config is not null) return config;
        }
        try
        {
            var loaded = LocalApiConfig.Load(ConfigFile);
            lock (gate)
            {
                config = loaded;
                stale = false;
            }
            return loaded;
        }
        catch (BackendException)
        {
            lock (gate)
            {
                config = null;
                stale = true;
            }
            throw;
        }
    }

    private void MarkStale()
    {
        lock (gate) stale = true;
    }

    public void Dispose() => http.Dispose();
}
