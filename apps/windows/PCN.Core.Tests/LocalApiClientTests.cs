using System.Net;
using System.Net.Sockets;
using System.Text;
using PCN.Core.LocalApi;
using PCN.Core.Models;
using PCN.Core.Presence;

namespace PCN.Core.Tests;

public class LocalApiClientTests
{
    private const string OldToken = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";
    private const string NewToken = "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210";

    private static readonly LocalApiClientOptions Fast = new()
    {
        RequestTimeout = TimeSpan.FromMilliseconds(300),
        StreamIdleTimeout = TimeSpan.FromMilliseconds(300),
    };

    private static string StatusJson => Fixture.Text("local-status.json");

    private static HttpResponseMessage Unauthorized() =>
        StubHandler.Json("""{"code": "unauthorized", "message": "missing or wrong token"}""", HttpStatusCode.Unauthorized);

    private static Task<BackendException> Fails(Func<Task> action) => Assert.ThrowsAsync<BackendException>(action);

    [Fact]
    public async Task SendsTheBearerTokenToTheConfiguredAddress()
    {
        using var dir = new TempDir();
        var file = dir.WriteConfig("http://127.0.0.1:7444", OldToken);
        var handler = new StubHandler(_ => StubHandler.Json(StatusJson));
        using var client = new LocalApiClient(file, handler, Fast);

        var status = await client.GetStatusAsync(TestContext.Current.CancellationToken);

        Assert.Equal("desktop-pc", status.Device);
        var request = Assert.Single(handler.Requests);
        Assert.Equal(HttpMethod.Get, request.Method);
        Assert.Equal("http://127.0.0.1:7444/v1/local/status", request.Uri.ToString());
        Assert.Equal($"Bearer {OldToken}", request.Authorization);
    }

    [Fact]
    public async Task KeepsAPathPrefixAndEscapesDeviceNames()
    {
        using var dir = new TempDir();
        var file = dir.WriteConfig("http://localhost:7444/pcn/", OldToken);
        var handler = new StubHandler(request => request.RequestUri!.AbsolutePath.EndsWith("/pause")
            ? StubHandler.Json("""{"name": "my pc/1", "paused": "after-job", "online": true}""")
            : StubHandler.Json("[]"));
        using var client = new LocalApiClient(file, handler, Fast);
        var ct = TestContext.Current.CancellationToken;

        await client.GetJobsAsync(ct);
        var device = await client.SetPauseAsync("my pc/1", PauseMode.AfterJob, ct);

        Assert.Equal("http://localhost:7444/pcn/v1/jobs?limit=100", handler.Requests[0].Uri.ToString());
        Assert.Equal("http://localhost:7444/pcn/v1/jobs?state=queued,assigned,running&limit=1000", handler.Requests[1].Uri.ToString());
        Assert.Equal("/pcn/v1/devices/my%20pc%2F1/pause", handler.Requests[2].Uri.AbsolutePath);
        Assert.Equal("""{"mode":"after-job"}""", handler.Requests[2].Body);
        Assert.Equal(PauseMode.AfterJob, device!.Paused);
    }

    [Fact]
    public async Task ResumeSendsAnEmptyMode()
    {
        using var dir = new TempDir();
        var handler = new StubHandler(_ => StubHandler.Status(HttpStatusCode.NoContent));
        using var client = new LocalApiClient(dir.WriteConfig("http://127.0.0.1:7444", OldToken), handler, Fast);

        Assert.Null(await client.SetPauseAsync("desktop-pc", PauseMode.Off, TestContext.Current.CancellationToken));
        Assert.Equal("""{"mode":""}""", handler.Requests[0].Body);
    }

    [Fact]
    public async Task RereadsTheFileAfter401AndRetriesWithTheNewToken()
    {
        using var dir = new TempDir();
        var file = dir.WriteConfig("http://127.0.0.1:7444", OldToken);
        var handler = new StubHandler(request =>
            request.Headers.Authorization?.Parameter == NewToken ? StubHandler.Json(StatusJson) : Unauthorized());
        using var client = new LocalApiClient(file, handler, Fast);
        var ct = TestContext.Current.CancellationToken;

        // First answer with the old token works the way the agent answers before a restart ...
        await Fails(() => client.GetStatusAsync(ct));
        Assert.Single(handler.Requests);

        // Then it writes its new token: the next 401 reads the file again and retries.
        dir.WriteConfig("http://127.0.0.1:7444", NewToken);
        var status = await client.GetStatusAsync(ct);

        Assert.Equal("desktop-pc", status.Device);
        Assert.Equal([$"Bearer {OldToken}", $"Bearer {OldToken}", $"Bearer {NewToken}"], handler.Requests.Select(r => r.Authorization));
    }

    [Fact]
    public async Task Unauthorized_WithAnUnchangedFileIsReportedWithoutRetrying()
    {
        using var dir = new TempDir();
        var handler = new StubHandler(_ => Unauthorized());
        using var client = new LocalApiClient(dir.WriteConfig("http://127.0.0.1:7444", OldToken), handler, Fast);

        var error = await Fails(() => client.GetDevicesAsync(TestContext.Current.CancellationToken));

        Assert.Equal(BackendErrorKind.Unauthorized, error.Kind);
        Assert.Equal("unauthorized", error.Code);
        Assert.Single(handler.Requests);
    }

    [Fact]
    public async Task RereadsTheFileAfterARefusedConnection()
    {
        using var dir = new TempDir();
        var file = dir.WriteConfig("http://127.0.0.1:7444", OldToken);
        var handler = new StubHandler(request => request.RequestUri!.Port == 7445
            ? StubHandler.Json(StatusJson)
            : throw new HttpRequestException("Connection refused", new SocketException((int)SocketError.ConnectionRefused)));
        using var client = new LocalApiClient(file, handler, Fast);
        var ct = TestContext.Current.CancellationToken;

        var error = await Fails(() => client.GetStatusAsync(ct));
        Assert.Equal(BackendErrorKind.AgentUnreachable, error.Kind);

        // The agent came back on another port with a new token.
        dir.WriteConfig("http://127.0.0.1:7445", NewToken);
        var status = await client.GetStatusAsync(ct);

        Assert.Equal("desktop-pc", status.Device);
        Assert.Equal("http://127.0.0.1:7445/v1/local/status", handler.Requests[^1].Uri.ToString());
        Assert.Equal($"Bearer {NewToken}", handler.Requests[^1].Authorization);
    }

    [Fact]
    public async Task MissingFileMeansNotSetUpUntilItAppears()
    {
        using var dir = new TempDir();
        var file = dir.File(LocalApiConfig.FileName);
        var agentRunning = true;
        var handler = new StubHandler(_ => agentRunning
            ? StubHandler.Json(StatusJson)
            : throw new HttpRequestException("Connection refused"));
        using var client = new LocalApiClient(file, handler, Fast);
        var ct = TestContext.Current.CancellationToken;

        var error = await Fails(() => client.GetStatusAsync(ct));
        Assert.Equal(BackendErrorKind.NotConfigured, error.Kind);
        Assert.Equal(ConfigProblem.Missing, error.ConfigProblem);
        Assert.Empty(handler.Requests);

        dir.WriteConfig("http://127.0.0.1:7444", OldToken);
        Assert.Equal("desktop-pc", (await client.GetStatusAsync(ct)).Device);

        // The agent stops and removes its copy: the next refused connection reads the file again.
        agentRunning = false;
        File.Delete(file);
        Assert.Equal(BackendErrorKind.NotConfigured, (await Fails(() => client.GetStatusAsync(ct))).Kind);
    }

    [Theory]
    [InlineData(HttpStatusCode.BadGateway, """{"code": "hub_unreachable", "message": "no route to host"}""", BackendErrorKind.HubUnreachable)]
    [InlineData(HttpStatusCode.ServiceUnavailable, "", BackendErrorKind.HubUnreachable)]
    [InlineData(HttpStatusCode.Forbidden, """{"code": "forbidden", "message": "local API is loopback only"}""", BackendErrorKind.Unauthorized)]
    [InlineData(HttpStatusCode.NotFound, "404 page not found", BackendErrorKind.Unavailable)]
    [InlineData(HttpStatusCode.MethodNotAllowed, "", BackendErrorKind.Unavailable)]
    [InlineData(HttpStatusCode.Conflict, """{"code": "conflict", "message": "device busy"}""", BackendErrorKind.Server)]
    [InlineData(HttpStatusCode.InternalServerError, "oops", BackendErrorKind.Server)]
    public async Task MapsErrorAnswers(HttpStatusCode status, string body, BackendErrorKind kind)
    {
        using var dir = new TempDir();
        var handler = new StubHandler(_ => new HttpResponseMessage(status) { Content = new StringContent(body) });
        using var client = new LocalApiClient(dir.WriteConfig("http://127.0.0.1:7444", OldToken), handler, Fast);

        var error = await Fails(() => client.WakeAsync("workstation", TestContext.Current.CancellationToken));

        Assert.Equal(kind, error.Kind);
        Assert.Equal((int)status, error.Status);
    }

    [Fact]
    public async Task UnreadableAnswersAreInvalidResponses()
    {
        using var dir = new TempDir();
        var handler = new StubHandler(_ => StubHandler.Json("<html>agent</html>"));
        using var client = new LocalApiClient(dir.WriteConfig("http://127.0.0.1:7444", OldToken), handler, Fast);

        Assert.Equal(BackendErrorKind.InvalidResponse, (await Fails(() => client.GetStatusAsync(TestContext.Current.CancellationToken))).Kind);
    }

    [Fact]
    public async Task SlowAgentCountsAsUnreachableButCallerCancellationPropagates()
    {
        using var dir = new TempDir();
        var handler = new StubHandler(async (_, ct) =>
        {
            await Task.Delay(Timeout.Infinite, ct);
            return StubHandler.Json(StatusJson);
        });
        using var client = new LocalApiClient(dir.WriteConfig("http://127.0.0.1:7444", OldToken), handler, Fast);

        var error = await Fails(() => client.GetStatusAsync(TestContext.Current.CancellationToken));
        Assert.Equal(BackendErrorKind.AgentUnreachable, error.Kind);
        Assert.Single(handler.Requests); // a timeout is not a restart: no second try

        using var cancel = new CancellationTokenSource(TimeSpan.FromMilliseconds(50));
        await Assert.ThrowsAnyAsync<OperationCanceledException>(() => client.GetStatusAsync(cancel.Token));
    }

    [Fact]
    public async Task ErrorsNeverContainTheToken()
    {
        using var dir = new TempDir();
        var handler = new StubHandler(_ => throw new HttpRequestException("Connection refused"));
        using var client = new LocalApiClient(dir.WriteConfig("http://127.0.0.1:7444", OldToken), handler, Fast);

        var error = await Fails(() => client.GetStatusAsync(TestContext.Current.CancellationToken));
        Assert.DoesNotContain(OldToken, error.ToString());
    }

    [Fact]
    public async Task PostsPresenceReports()
    {
        using var dir = new TempDir();
        var handler = new StubHandler(_ => StubHandler.Status(HttpStatusCode.NoContent));
        using var client = new LocalApiClient(dir.WriteConfig("http://127.0.0.1:7444", OldToken), handler, Fast);

        await client.ReportPresenceAsync(new PresenceReport(true, TimeSpan.FromSeconds(95)), TestContext.Current.CancellationToken);

        var request = Assert.Single(handler.Requests);
        Assert.Equal(HttpMethod.Post, request.Method);
        Assert.Equal("/v1/local/presence", request.Uri.AbsolutePath);
        Assert.Equal("""{"fullscreen":true,"idle":"1m35s"}""", request.Body);
    }

    [Fact]
    public async Task LiveStream_OpensThenYieldsEvents()
    {
        using var dir = new TempDir();
        var handler = new StubHandler(_ => new HttpResponseMessage(HttpStatusCode.OK)
        {
            Content = new StreamContent(new MemoryStream(Fixture.Bytes("events.txt"))),
        });
        using var client = new LocalApiClient(dir.WriteConfig("http://127.0.0.1:7444", OldToken), handler, Fast);

        var updates = new List<LiveUpdate>();
        await foreach (var update in client.GetLiveUpdatesAsync(TestContext.Current.CancellationToken)) updates.Add(update);

        Assert.True(updates[0].IsOpened);
        // "not json" is skipped; an unknown type is passed on and ignored by the model.
        Assert.Equal(["device.updated", "job.updated", "something.new"], updates.Skip(1).Select(u => u.Event!.Type));
        Assert.Equal("workstation", updates[1].Event!.Device!.Name);
        Assert.Equal(JobState.Failed, updates[2].Event!.Job!.State);
        Assert.Equal("/v1/events", Assert.Single(handler.Requests).Uri.AbsolutePath);
    }

    [Fact]
    public async Task LiveStream_SilenceEndsTheStream()
    {
        using var dir = new TempDir();
        var handler = new StubHandler(_ => new HttpResponseMessage(HttpStatusCode.OK) { Content = new StreamContent(new SilentStream()) });
        using var client = new LocalApiClient(dir.WriteConfig("http://127.0.0.1:7444", OldToken), handler, Fast);

        var opened = false;
        var error = await Assert.ThrowsAsync<BackendException>(async () =>
        {
            await foreach (var update in client.GetLiveUpdatesAsync(TestContext.Current.CancellationToken)) opened |= update.IsOpened;
        });

        Assert.True(opened);
        Assert.Equal(BackendErrorKind.AgentUnreachable, error.Kind);
    }

    [Fact]
    public async Task LiveStream_RejectedTokenIsReported()
    {
        using var dir = new TempDir();
        var handler = new StubHandler(_ => Unauthorized());
        using var client = new LocalApiClient(dir.WriteConfig("http://127.0.0.1:7444", OldToken), handler, Fast);

        var error = await Assert.ThrowsAsync<BackendException>(async () =>
        {
            await foreach (var _ in client.GetLiveUpdatesAsync(TestContext.Current.CancellationToken)) { }
        });
        Assert.Equal(BackendErrorKind.Unauthorized, error.Kind);
    }

    /// <summary>A response body that never sends a byte, like a hung agent.</summary>
    private sealed class SilentStream : Stream
    {
        public override bool CanRead => true;
        public override bool CanSeek => false;
        public override bool CanWrite => false;
        public override long Length => throw new NotSupportedException();
        public override long Position { get => 0; set => throw new NotSupportedException(); }
        public override void Flush() { }
        public override int Read(byte[] buffer, int offset, int count) => throw new NotSupportedException();
        public override long Seek(long offset, SeekOrigin origin) => throw new NotSupportedException();
        public override void SetLength(long value) => throw new NotSupportedException();
        public override void Write(byte[] buffer, int offset, int count) => throw new NotSupportedException();

        public override async ValueTask<int> ReadAsync(Memory<byte> buffer, CancellationToken cancellationToken = default)
        {
            await Task.Delay(Timeout.Infinite, cancellationToken);
            return 0;
        }
    }
}
