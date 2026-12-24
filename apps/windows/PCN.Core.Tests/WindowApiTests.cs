using System.Net;
using PCN.Core.Display;
using PCN.Core.LocalApi;
using PCN.Core.Models;
using PCN.Core.Wire;

namespace PCN.Core.Tests;

public class WindowApiTests
{
    private static readonly LocalApiClientOptions Fast = new()
    {
        RequestTimeout = TimeSpan.FromMilliseconds(500),
        StreamIdleTimeout = TimeSpan.FromMilliseconds(500),
    };

    private static (LocalApiClient Client, StubHandler Handler, TempDir Dir) Client(Func<HttpRequestMessage, HttpResponseMessage> respond)
    {
        var dir = new TempDir();
        var handler = new StubHandler(respond);
        return (new LocalApiClient(dir.WriteConfig("http://127.0.0.1:7444", new string('a', 64)), handler, Fast), handler, dir);
    }

    private static CancellationToken Token => TestContext.Current.CancellationToken;

    [Fact]
    public void ReadsStatistics()
    {
        var stats = WireFormat.ParseStats(Fixture.Bytes("stats.json"));
        Assert.Equal(StatsBucket.Day, stats.Bucket);
        Assert.Equal(StatsGroup.Device, stats.Group);
        Assert.Equal(3, stats.Buckets.Count);
        Assert.Empty(stats.Buckets[1].Rows);
        Assert.Equal(new DateTimeOffset(2026, 12, 16, 0, 0, 0, TimeSpan.FromHours(1)), stats.Buckets[2].Start);
        var pc = stats.Buckets[0].Rows.Single(r => r.Key == "pc");
        Assert.Equal((4, 4, 0, 0), (pc.Jobs, pc.Succeeded, pc.Failed, pc.Cancelled));
        Assert.Equal(TimeSpan.FromMinutes(40), pc.Compute);
        Assert.Equal(TimeSpan.FromMinutes(9), pc.MedianRun);
        Assert.Equal(new TimeSpan(1, 42, 3), stats.Totals.Single(r => r.Key == "pc").Compute);
        Assert.Equal(("vps", 5, TimeSpan.FromMinutes(85)), (stats.Saved!.BaselineTag, stats.Saved.Jobs, stats.Saved.Time));
    }

    [Fact]
    public void StatisticsWithoutBaselineHaveNoSaved()
    {
        var stats = WireFormat.ParseStats("""{"bucket":"hour","group":"project","buckets":null,"totals":null}"""u8.ToArray());
        Assert.Null(stats.Saved);
        Assert.Equal(StatsBucket.Hour, stats.Bucket);
        Assert.Equal(StatsGroup.Project, stats.Group);
        Assert.Empty(stats.Buckets);
    }

    [Fact]
    public void ReadsLocalSettings()
    {
        var s = WireFormat.ParseLocalSettings(Fixture.Bytes("local-settings.json"));
        Assert.Equal(WhileActive.Gentle, s.WhileActive);
        Assert.Equal([WhileActive.Full, WhileActive.Gentle, WhileActive.Away], s.Modes);
        Assert.Equal((10.0, 16L << 30, true), (s.Limits.Cpus, s.Limits.Memory, s.Limits.Gpu));
        Assert.Equal(40L << 30, s.CacheLimit);
        Assert.Equal((12, 24L << 30, true), (s.Hardware.Cpus, s.Hardware.Memory, s.Hardware.Gpu));
        Assert.Equal(13314398617L, s.Hardware.CacheUsed);
    }

    [Fact]
    public void ReadsReasonCodes()
    {
        var device = WireFormat.TryParseDevice("""
            {"name":"pc","online":true,"blocked":"GPU busy (93 %)",
             "blocked_reason":{"code":"gpu_busy","args":{"percent":"93"}},"wake":{"auto":true,"idle_off":"0s"}}
            """u8.ToArray())!;
        Assert.Equal("gpu_busy", device.BlockedReason!.Code);
        Assert.Equal("93", device.BlockedReason.Args["percent"]);
        Assert.True(device.Wakeable);
        Assert.True(device.AutoWake);

        var job = WireFormat.ParseJobs("""
            [{"id":"j1","state":"queued","waiting":"no device runs jobs yet","waiting_reason":{"code":"no_device"},
              "timings":{"run":"2m30s"},
              "estimates":[{"device":"vps","eligible":false,"reason":"architecture","reason_code":{"code":"arch"}},
                           {"device":"pc","eligible":true,"basis":"5 runs here","basis_code":{"code":"runs_here","args":{"runs":"5"}},"run":"4m0s"}]}]
            """u8.ToArray()).Single();
        Assert.Equal("no_device", job.WaitingReason!.Code);
        Assert.Empty(job.WaitingReason.Args);
        Assert.Equal(TimeSpan.FromSeconds(150), job.RunTime);
        Assert.Equal("arch", job.Estimates[0].ReasonCode!.Code);
        Assert.Equal(("runs_here", "5"), (job.Estimates[1].BasisCode!.Code, job.Estimates[1].BasisCode!.Args["runs"]));
        Assert.Equal("5 runs here", job.Estimates[1].Basis);
        Assert.Equal(TimeSpan.FromMinutes(4), job.Estimates[1].Run);
    }

    [Fact]
    public void OldAnswersStillRead()
    {
        var device = WireFormat.TryParseDevice("""{"name":"pc","blocked":"gaming"}"""u8.ToArray())!;
        Assert.Null(device.BlockedReason);
        Assert.False(device.AutoWake);
        var status = WireFormat.ParseLocalStatus("""{"device":"pc","hub_reachable":true}"""u8.ToArray());
        Assert.Null(status.Hub);
        Assert.Null(status.ConnectedSince);
        Assert.Null(status.BlockedReason);
    }

    [Fact]
    public void StatusNamesHubAndSince()
    {
        var status = WireFormat.ParseLocalStatus("""
            {"device":"pc","hub":"https://hub.home.arpa:7443","hub_reachable":true,"connected_since":"2026-12-18T20:01:02Z",
             "blocked":"gaming","blocked_reason":{"code":"gaming"}}
            """u8.ToArray());
        Assert.Equal("https://hub.home.arpa:7443", status.Hub);
        Assert.Equal(new DateTimeOffset(2026, 12, 18, 20, 1, 2, TimeSpan.Zero), status.ConnectedSince);
        Assert.Equal("gaming", status.BlockedReason!.Code);
    }

    [Fact]
    public async Task AsksForJobsByTimeAndPage()
    {
        var (client, handler, dir) = Client(_ => StubHandler.Json("[]"));
        using var _d = dir;
        using var _c = client;
        await client.GetJobsAsync(new JobQuery
        {
            Project = "web shop",
            Device = "pc",
            States = [JobState.Failed, JobState.TimedOut],
            Since = new DateTimeOffset(2026, 12, 18, 0, 0, 0, TimeSpan.FromHours(1)),
            Until = new DateTimeOffset(2026, 12, 19, 0, 0, 0, TimeSpan.FromHours(1)),
            Before = "j-41",
            Limit = 50,
        }, Token);
        Assert.Equal(
            "/v1/jobs?state=failed,timed_out&project=web%20shop&device=pc&since=2026-12-17T23%3A00%3A00Z&until=2026-12-18T23%3A00%3A00Z&before=j-41&limit=50",
            handler.Requests.Single().Uri.PathAndQuery);
    }

    [Fact]
    public async Task AsksForStatisticsInTheZone()
    {
        var (client, handler, dir) = Client(_ => StubHandler.Json(Fixture.Text("stats.json")));
        using var _d = dir;
        using var _c = client;
        var stats = await client.GetStatsAsync(new StatsQuery(
            new DateTimeOffset(2026, 12, 14, 0, 0, 0, TimeSpan.FromHours(1)),
            new DateTimeOffset(2026, 12, 21, 0, 0, 0, TimeSpan.FromHours(1)),
            StatsBucket.Day, "Europe/Berlin", StatsGroup.Project), Token);
        Assert.Equal(3, stats.Buckets.Count);
        Assert.Equal(
            "/v1/stats?from=2026-12-13T23%3A00%3A00Z&to=2026-12-20T23%3A00%3A00Z&bucket=day&tz=Europe%2FBerlin&group=project",
            handler.Requests.Single().Uri.PathAndQuery);
    }

    [Fact]
    public async Task SettingsRefusalCarriesEveryField()
    {
        var (client, handler, dir) = Client(_ => StubHandler.Json(Fixture.Text("settings-refused.json"), HttpStatusCode.BadRequest));
        using var _d = dir;
        using var _c = client;
        var error = await Assert.ThrowsAsync<BackendException>(() => client.PutSettingsAsync(
            new LocalSettingsUpdate { Cpus = 40, CacheLimit = 1L << 30, WhileActive = WhileActive.Away }, Token));
        Assert.Equal("must be from 1 to 12", error.Fields["limits.cpus"]);
        Assert.Equal("must be at least 2.0 GiB", error.Fields["cache_limit"]);
        var request = handler.Requests.Single();
        Assert.Equal(HttpMethod.Put, request.Method);
        Assert.Equal("/v1/local/settings", request.Uri.PathAndQuery);
        Assert.Equal("""{"while_active":"away","limits":{"cpus":40},"cache_limit":1073741824}""", request.Body);
    }

    [Fact]
    public async Task SettingsUpdateSendsOnlyWhatChanged()
    {
        var (client, handler, dir) = Client(_ => StubHandler.Json(Fixture.Text("local-settings.json")));
        using var _d = dir;
        using var _c = client;
        var s = await client.PutSettingsAsync(new LocalSettingsUpdate { Gpu = false }, Token);
        Assert.Equal("""{"limits":{"gpu":false}}""", handler.Requests.Single().Body);
        Assert.Equal(WhileActive.Gentle, s.WhileActive);
    }

    [Fact]
    public async Task ClearingTheCacheWhileBusyFails()
    {
        var (client, _, dir) = Client(_ => StubHandler.Json("""{"code":"busy","message":"a job runs"}""", HttpStatusCode.Conflict));
        using var _d = dir;
        using var _c = client;
        var error = await Assert.ThrowsAsync<BackendException>(() => client.ClearCacheAsync(Token));
        Assert.Equal("busy", error.Code);
        Assert.Empty(error.Fields);
    }

    [Fact]
    public async Task ClearingTheCacheReportsFreedBytes()
    {
        var (client, handler, dir) = Client(_ => StubHandler.Json("""{"freed": 13314398617}"""));
        using var _d = dir;
        using var _c = client;
        Assert.Equal(13314398617L, await client.ClearCacheAsync(Token));
        Assert.Equal(HttpMethod.Post, handler.Requests.Single().Method);
    }

    [Fact]
    public async Task ChangesAutoWakeAndCancels()
    {
        var (client, handler, dir) = Client(_ => StubHandler.Json("""{"name":"vps"}"""));
        using var _d = dir;
        using var _c = client;
        await client.SetAutoWakeAsync("pc", true, Token);
        await client.CancelJobAsync("j 1", Token);
        Assert.Equal(
            ["PUT /v1/devices/pc/wake {\"auto\":true}", "POST /v1/jobs/j%201/cancel "],
            handler.Requests.Select(r => $"{r.Method} {r.Uri.PathAndQuery} {r.Body}"));
    }

    [Fact]
    public async Task PlacesJobsAndExtendsDevices()
    {
        var (client, handler, dir) = Client(_ => StubHandler.Json("{}"));
        using var _d = dir;
        using var _c = client;
        await client.PlaceAsync("j 1", new Placement { Device = "pc", Force = true, First = true, By = "mac" }, Token);
        await client.PlaceAsync("j1", Placement.None, Token);
        await client.ExtendAsync("pc", new DateTimeOffset(2026, 12, 25, 1, 0, 0, TimeSpan.FromHours(1)), Token);
        await client.EndExtensionAsync("pc", Token);
        Assert.Equal(
            [
                "PUT /v1/jobs/j%201/placement {\"device\":\"pc\",\"force\":true,\"first\":true}", "PUT /v1/jobs/j1/placement {}",
                "PUT /v1/devices/pc/extension {\"until\":\"2026-12-25T00:00:00Z\"}", "DELETE /v1/devices/pc/extension ",
            ],
            handler.Requests.Select(r => $"{r.Method} {r.Uri.PathAndQuery} {r.Body}"));
    }

    [Fact]
    public async Task ARefusedPlacementSaysWhy()
    {
        var (client, _, dir) = Client(_ => StubHandler.Json(
            """{"code":"not_possible","message":"too little memory","reason":{"code":"too_little_memory"}}""", HttpStatusCode.Conflict));
        using var _d = dir;
        using var _c = client;
        var refused = await Assert.ThrowsAsync<BackendException>(() => client.PlaceAsync("j1", new Placement { Device = "mac" }, Token));
        Assert.Equal(("not_possible", "too_little_memory"), (refused.Code, refused.Reason!.Code));
        var de = new Texts(new ReswStrings("de-DE"), System.Globalization.CultureInfo.GetCultureInfo("de-DE"));
        Assert.Equal(de.Reason(refused.Reason, null), de.LoadProblem(refused));
    }

    [Fact]
    public void ReadsExtensionAndPlacement()
    {
        var device = WireFormat.TryParseDevice("""
            {"name":"pc","online":true,"paused":"","extension":{"until":"2026-12-25T00:00:00Z","by":"mac","then":"after-job"}}
            """u8.ToArray())!;
        var until = new DateTimeOffset(2026, 12, 25, 0, 0, 0, TimeSpan.Zero);
        Assert.Equal(new Extension(until, "mac", PauseMode.AfterJob), device.Extension);
        Assert.NotNull(device.ExtensionAt(until.AddMinutes(-1)));
        Assert.Null(device.ExtensionAt(until));
        var job = WireFormat.ParseJobs("""
            [{"id":"j1","state":"queued","placement":{"device":"pc","first":true,"by":"mac"},
              "estimates":[{"device":"pc","eligible":false,"can_force":true}]}]
            """u8.ToArray()).Single();
        Assert.Equal(new Placement { Device = "pc", First = true, By = "mac" }, job.Placement);
        Assert.True(job.Estimates[0].CanForce);
    }

    [Fact]
    public async Task InvitesAndRemovesDevices()
    {
        var (client, handler, dir) = Client(r => r.Method == HttpMethod.Delete
            ? StubHandler.Status(HttpStatusCode.NoContent)
            : StubHandler.Json("""
                {"id":"a b","state":"answered","device":"air","system":"macOS","replaces":true,"tries_left":3,"expires":"2026-12-23T18:00:00Z"}
                """));
        using var _d = dir;
        using var _c = client;
        var made = await client.InviteAsync(["agent"], Token);
        Assert.Equal(new Invitation
        {
            Id = "a b", State = InvitationState.Answered, Device = "air", System = "macOS", Replaces = true, TriesLeft = 3,
            Expires = new DateTimeOffset(2026, 12, 23, 18, 0, 0, TimeSpan.Zero),
        }, made);
        await client.GetInvitationAsync("a b", Token);
        await client.ConfirmInvitationAsync("a b", "123456", Token);
        await client.WithdrawInvitationAsync("a b", Token);
        await client.RemoveDeviceAsync("air", Token);
        Assert.Equal(
            [
                "POST /v1/invitations {\"roles\":[\"agent\"]}", "GET /v1/invitations/a%20b ",
                "POST /v1/invitations/a%20b/confirm {\"number\":\"123456\"}", "DELETE /v1/invitations/a%20b ", "DELETE /v1/devices/air ",
            ],
            handler.Requests.Select(r => $"{r.Method} {r.Uri.PathAndQuery} {r.Body}"));
    }

    [Fact]
    public async Task ReadsLogs()
    {
        var (client, handler, dir) = Client(_ => new HttpResponseMessage(HttpStatusCode.OK) { Content = new StringContent("step 1\nstep 2\n") });
        using var _d = dir;
        using var _c = client;
        var log = await client.GetLogAsync("j1", 10, Token);
        Assert.Equal("step 1\nstep 2\n", log.Text);
        Assert.Equal(10 + 14, log.Next);
        Assert.Equal(["/v1/jobs/j1/logs?offset=10"], handler.Requests.Select(r => r.Uri.PathAndQuery));
    }

    [Fact]
    public async Task FollowsALogUntilItEnds()
    {
        var (client, handler, dir) = Client(_ => new HttpResponseMessage(HttpStatusCode.OK) { Content = new StringContent("a\nb\n") });
        using var _d = dir;
        using var _c = client;
        var chunks = new List<string>();
        await foreach (var chunk in client.FollowLogAsync("j1", 0, Token)) chunks.Add(chunk);
        Assert.Equal("a\nb\n", string.Concat(chunks));
        Assert.Equal("/v1/jobs/j1/logs?offset=0&follow=1", handler.Requests.Single().Uri.PathAndQuery);
    }
}
