using System.Text;
using PCN.Core.Models;
using PCN.Core.Wire;

namespace PCN.Core.Tests;

public class DecodingTests
{
    [Fact]
    public void Devices_ReadEveryFieldTheAppShows()
    {
        var devices = Fixture.Devices();

        // The entry without a name is dropped, the rest keep their order.
        Assert.Equal(["desktop-pc", "macbook-pro", "workstation", "vps"], devices.Select(d => d.Name));

        var pc = devices[0];
        Assert.Equal(["home", "gpu"], pc.Tags);
        Assert.Equal("linux", pc.Os);
        Assert.Equal("amd64", pc.Arch);
        Assert.True(pc.Online);
        Assert.Equal(PauseMode.AfterJob, pc.Paused);
        Assert.Equal("gaming", pc.Blocked);
        Assert.Equal(3, pc.Limits.MaxJobs);
        Assert.Equal(16, pc.Limits.Cpus);
        Assert.Equal(34359738368, pc.Limits.Memory);
        Assert.True(pc.Limits.Gpu);
        Assert.Equal(87.5, pc.Load.CpuPercent);
        Assert.Equal(8589934592, pc.Load.MemFree);
        Assert.Equal(3221225472, pc.Load.CacheUsed);
        Assert.Equal(["j-abcdefghij"], pc.Running);
        Assert.Equal("0.2.0", pc.Version);
        Assert.True(pc.Wakeable);
        Assert.False(pc.IsVps);

        // Nanoseconds are cut to .NET's 100 ns ticks; the offset is kept.
        var seen = pc.LastSeen!.Value;
        Assert.Equal(TimeSpan.FromHours(1), seen.Offset);
        Assert.Equal(new DateTimeOffset(2026, 12, 17, 20, 18, 3, TimeSpan.Zero).AddTicks(1234567), seen.ToUniversalTime());
    }

    [Fact]
    public void Devices_OptionalFieldsAndNullListsAreEmpty()
    {
        var mac = Fixture.Device("macbook-pro");
        Assert.Equal(PauseMode.Off, mac.Paused);
        Assert.Null(mac.Blocked);
        Assert.Empty(mac.Running); // "running": null
        Assert.Equal(16L << 30, mac.Limits.Memory); // "16G"
        Assert.False(mac.Wakeable); // no "wake" key

        var vps = Fixture.Device("vps");
        Assert.True(vps.IsVps);
        Assert.False(vps.Wakeable); // "wake": null
        Assert.Null(vps.Version);
        Assert.Null(vps.LastSeen);
        Assert.Equal("", vps.Os);

        Assert.True(Fixture.Device("workstation").Wakeable);
    }

    [Fact]
    public void Jobs_ReadSpecStateTimesAndForecast()
    {
        var jobs = Fixture.Jobs();
        Assert.Equal(6, jobs.Count); // the job without an ID is dropped

        var running = Fixture.Job("j-abcdefghij");
        Assert.Equal(JobState.Running, running.State);
        Assert.Equal("example", running.Spec.Project);
        Assert.Equal("api-tests", running.Spec.Label);
        Assert.Equal("test", running.Spec.Kind);
        Assert.Equal(TimeSpan.FromMinutes(30), running.Spec.Timeout);
        Assert.Equal(4, running.Spec.Cpus);
        Assert.Equal(6442450944, running.Spec.Memory);
        Assert.False(running.Spec.Gpu);
        Assert.Equal("desktop-pc", running.Device);
        Assert.Equal("macbook-pro", running.SubmittedBy);
        Assert.Equal("3f2c1ab", running.Commit);
        Assert.True(running.Dirty);
        Assert.Equal(TimeSpan.FromMinutes(12), running.Forecast);
        Assert.Equal(new DateTimeOffset(2026, 12, 17, 21, 10, 0, 500, TimeSpan.Zero), running.Created);
        Assert.Equal(new DateTimeOffset(2026, 12, 17, 21, 10, 4, TimeSpan.Zero), running.Started);
        Assert.Null(running.Finished);
        Assert.Null(running.ExitCode);

        var failed = Fixture.Job("j-zyxwvutsrq");
        Assert.Equal(JobState.Failed, failed.State);
        Assert.Equal(2, failed.ExitCode);
        Assert.Equal("exit status 2", failed.Error);
        Assert.Equal(4L << 30, failed.Spec.Memory); // "4G"
        Assert.Equal(TimeSpan.FromMinutes(4), failed.Elapsed(Fixture.Now));

        var sharded = Fixture.Job("j-shard00002");
        Assert.Equal(JobState.Assigned, sharded.State);
        Assert.Equal("e2e 2/4", sharded.Spec.Label);
        Assert.Equal(TimeSpan.FromSeconds(390), sharded.Forecast);
        Assert.Null(sharded.Started);

        var queued = Fixture.Job("j-queued0001");
        Assert.True(queued.Spec.Gpu);
        Assert.Null(queued.Device);

        // Go's zero time means "not set".
        var local = Fixture.Job("j-local00001");
        Assert.True(local.Local);
        Assert.Null(local.Started);
        Assert.Equal(0, local.ExitCode);
    }

    [Fact]
    public void Jobs_ReadEstimatesBestFirstAndTheReasonAJobWaits()
    {
        var queued = Fixture.Job("j-queued0001");
        Assert.Equal("no free slot", queued.Waiting);
        Assert.Null(queued.Forecast);
        Assert.Equal(["desktop-pc", "workstation", "macbook-pro", "vps"], queued.Estimates.Select(e => e.Device));

        var busy = queued.Estimates[0];
        Assert.True(busy.Eligible);
        Assert.True(busy.Busy);
        Assert.Equal(TimeSpan.FromMinutes(9), busy.Wait);
        Assert.Null(busy.Wake);
        Assert.Equal(TimeSpan.FromMinutes(18), busy.Finish);
        Assert.Null(busy.Reason);

        var asleep = queued.Estimates[1];
        Assert.True(asleep.Eligible);
        Assert.False(asleep.Busy);
        Assert.Null(asleep.Wait);
        Assert.Equal(TimeSpan.FromMinutes(1), asleep.Wake);
        Assert.Equal(TimeSpan.FromMinutes(80), asleep.Finish);

        var cannot = queued.Estimates[2];
        Assert.False(cannot.Eligible);
        Assert.Equal("no GPU", cannot.Reason);
        Assert.Null(cannot.Finish);

        var running = Fixture.Job("j-abcdefghij");
        Assert.Equal(TimeSpan.FromMinutes(12), running.Forecast);
        Assert.Null(running.Waiting);
        Assert.Equal(["desktop-pc", "macbook-pro", "vps"], running.Estimates.Select(e => e.Device));

        // Finished jobs carry none.
        Assert.Empty(Fixture.Job("j-zyxwvutsrq").Estimates);
        Assert.Null(Fixture.Job("j-zyxwvutsrq").Waiting);
    }

    [Fact]
    public void Estimates_MissingOrMalformedFieldsKeepTheJob()
    {
        var json = """
            [{"id": "j-1", "state": "queued", "forecast": "soon", "waiting": 3,
              "estimates": [
                {"device": "pc", "eligible": true, "busy": "yes", "wait": 540, "wake": "-1m0s", "finish": "0s"},
                {"eligible": true, "finish": "5m0s"},
                {"device": "", "eligible": true},
                "mac",
                null,
                {"device": "nas"}
              ]},
             {"id": "j-2", "state": "queued", "estimates": {"device": "pc"}},
             {"id": "j-3", "state": "running", "estimates": null, "forecast": "-5m0s"},
             {"id": "j-4", "state": "running"}]
            """;
        var jobs = WireFormat.ParseJobs(Encoding.UTF8.GetBytes(json));
        Assert.Equal(["j-1", "j-2", "j-3", "j-4"], jobs.Select(j => j.Id));

        var first = jobs[0];
        Assert.Null(first.Forecast);
        Assert.Null(first.Waiting);
        // Estimates without a device name are dropped, the rest keep their order.
        Assert.Equal(["pc", "nas"], first.Estimates.Select(e => e.Device));
        var pc = first.Estimates[0];
        Assert.True(pc.Eligible);
        Assert.False(pc.Busy);
        Assert.Null(pc.Wait);
        Assert.Null(pc.Wake);
        Assert.Null(pc.Finish);
        var nas = first.Estimates[1];
        Assert.False(nas.Eligible);
        Assert.Null(nas.Reason);

        Assert.Empty(jobs[1].Estimates);
        Assert.Empty(jobs[2].Estimates);
        Assert.Null(jobs[2].Forecast);
        Assert.Empty(jobs[3].Estimates);
        Assert.Null(jobs[3].Forecast);
    }

    [Fact]
    public void LocalStatus_ReadsRunningJobsAndPower()
    {
        var status = Fixture.Status();
        Assert.Equal("desktop-pc", status.Device);
        Assert.Equal("0.2.0", status.AgentVersion);
        Assert.True(status.HubReachable);
        Assert.Equal(PauseMode.Off, status.Paused);
        Assert.Null(status.Blocked); // "" means not blocked
        Assert.Equal(PowerSource.Ac, status.Power);
        Assert.Equal("j-abcdefghij", Assert.Single(status.Running).Id);
        Assert.Equal(3400000000, status.CacheUsed);
        Assert.Equal(21474836480, status.CacheLimit);
    }

    [Fact]
    public void LocalStatus_FreshAgentWithNullListAndNoPower()
    {
        var status = Fixture.IdleStatus();
        Assert.False(status.HubReachable);
        Assert.Equal(PauseMode.Now, status.Paused);
        Assert.Empty(status.Running);
        Assert.Equal(PowerSource.Unknown, status.Power);
        Assert.Null(status.Blocked);
    }

    [Theory]
    [InlineData("null")]
    [InlineData("[]")]
    public void Lists_NullOrEmptyAreEmpty(string json)
    {
        Assert.Empty(WireFormat.ParseDevices(Encoding.UTF8.GetBytes(json)));
        Assert.Empty(WireFormat.ParseJobs(Encoding.UTF8.GetBytes(json)));
    }

    [Theory]
    [InlineData("{\"devices\": []}")]
    [InlineData("not json")]
    [InlineData("")]
    public void Lists_UnusableAnswersThrowFormatException(string json)
    {
        Assert.Throws<FormatException>(() => WireFormat.ParseDevices(Encoding.UTF8.GetBytes(json)));
        Assert.Throws<FormatException>(() => WireFormat.ParseJobs(Encoding.UTF8.GetBytes(json)));
    }

    [Theory]
    [InlineData("[]")]
    [InlineData("<html>")]
    public void LocalStatus_UnusableAnswersThrowFormatException(string json) =>
        Assert.Throws<FormatException>(() => WireFormat.ParseLocalStatus(Encoding.UTF8.GetBytes(json)));

    [Fact]
    public void Fields_OfTheWrongTypeAreIgnored()
    {
        var json = """
            [{"name": "odd", "online": "yes", "tags": "home", "running": [1, "j-1", null],
              "limits": {"max_jobs": 2.5, "cpus": "many"}, "load": [], "last_seen": "yesterday"}]
            """;
        var device = Assert.Single(WireFormat.ParseDevices(Encoding.UTF8.GetBytes(json)));
        Assert.False(device.Online);
        Assert.Empty(device.Tags);
        Assert.Equal(["j-1"], device.Running);
        Assert.Equal(0, device.Limits.Cpus);
        Assert.Null(device.LastSeen);
    }

    [Fact]
    public void Events_TypeFromJsonOrFromTheSseEventName()
    {
        var device = WireFormat.TryParseEvent("""{"type": "device.updated", "device": {"name": "nas", "online": true}}""");
        Assert.Equal(HubEvent.DeviceUpdated, device!.Type);
        Assert.Equal("nas", device.Device!.Name);
        Assert.Null(device.Job);

        var job = WireFormat.TryParseEvent("""{"at": "2026-12-17T21:18:04Z", "job": {"id": "j-1", "state": "succeeded"}}""", "job.updated");
        Assert.Equal(HubEvent.JobUpdated, job!.Type);
        Assert.Equal(JobState.Succeeded, job.Job!.State);
        Assert.Empty(job.Job.Estimates); // events carry none
        Assert.Equal(new DateTimeOffset(2026, 12, 17, 21, 18, 4, TimeSpan.Zero), job.At);

        Assert.Equal("", WireFormat.TryParseEvent("""{"job": {"id": "j-1"}}""", "message")!.Type);
        Assert.Null(WireFormat.TryParseEvent("not json"));
        Assert.Null(WireFormat.TryParseEvent("[1]"));
    }

    [Fact]
    public void ApiError_ReadsCodeAndMessage()
    {
        var error = WireFormat.TryParseApiError(Fixture.Bytes("hub-unreachable.json"));
        Assert.Equal(ApiError.HubUnreachableCode, error!.Code);
        Assert.Contains("no route to host", error.Message);

        Assert.Null(WireFormat.TryParseApiError(Encoding.UTF8.GetBytes("Bad Gateway")));
        Assert.Null(WireFormat.TryParseApiError(Encoding.UTF8.GetBytes("""{"message": "no code"}""")));
        Assert.Null(WireFormat.TryParseApiError(ReadOnlyMemory<byte>.Empty));
    }

    [Theory]
    [InlineData("", PauseMode.Off)]
    [InlineData("now", PauseMode.Now)]
    [InlineData("after-job", PauseMode.AfterJob)]
    [InlineData("some-future-mode", PauseMode.Now)]
    public void PauseModes_ParseAndWrite(string wire, PauseMode mode)
    {
        Assert.Equal(mode, PauseModes.Parse(wire));
        if (wire is "" or "now" or "after-job") Assert.Equal(wire, mode.ToWire());
    }

    [Theory]
    [InlineData("queued", JobState.Queued, false, false)]
    [InlineData("assigned", JobState.Assigned, false, true)]
    [InlineData("running", JobState.Running, false, true)]
    [InlineData("succeeded", JobState.Succeeded, true, false)]
    [InlineData("failed", JobState.Failed, true, false)]
    [InlineData("cancelled", JobState.Cancelled, true, false)]
    [InlineData("timed_out", JobState.TimedOut, true, false)]
    [InlineData("lost", JobState.Lost, true, false)]
    [InlineData("paused-by-moon", JobState.Unknown, false, false)]
    public void JobStates_Parse(string wire, JobState state, bool terminal, bool active)
    {
        Assert.Equal(state, JobStates.Parse(wire));
        Assert.Equal(terminal, state.IsTerminal());
        Assert.Equal(active, state.IsActive());
    }
}
