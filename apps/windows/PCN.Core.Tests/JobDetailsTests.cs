using System.Globalization;
using System.Text;
using PCN.Core.Display;
using PCN.Core.Models;
using PCN.Core.Wire;
using Xunit;

namespace PCN.Core.Tests;

/// <summary>What the "Details" of a job card show.</summary>
public sealed class JobDetailsTests
{
    private static readonly Texts En = new(new ReswStrings("en-US"), CultureInfo.GetCultureInfo("en-US"), TimeZoneInfo.Utc);
    private static readonly Texts De = new(new ReswStrings("de-DE"), CultureInfo.GetCultureInfo("de-DE"), TimeZoneInfo.Utc);

    private const string Open = """
        {"id": "j-1", "state": "running", "device": "pc", "forecast": "10m0s", "started": "2026-12-19T14:00:00Z",
         "spec": {"project": "web-shop", "name": "api-tests"},
         "comparison": [
           {"device": "pc", "eligible": true, "run": "10m0s", "basis_code": {"code": "runs_here"}},
           {"device": "laptop", "eligible": true, "busy": true, "run": "12m10s", "basis_code": {"code": "runs_elsewhere"}},
           {"device": "box", "eligible": true, "wake": "1m0s", "run": "10m0s", "basis_code": {"code": "no_history"}},
           {"device": "mac", "eligible": false, "run": "15m0s", "reason": "too little memory", "reason_code": {"code": "too_little_memory"}},
           {"device": "vps", "eligible": false, "reason": "avoided by the project", "reason_code": {"code": "avoided"}}]}
        """;

    private static Job Read(string json) => WireFormat.ParseJobs(Encoding.UTF8.GetBytes("[" + json + "]")).Single();

    private static Device Pc(string load) =>
        WireFormat.ParseDevices(Encoding.UTF8.GetBytes($$"""[{"name": "pc", "load": {{load}}}]""")).Single();

    private static string Lines(JobDetails? details) =>
        string.Join("\n", details!.Comparison.Select(l => l.Device + " | " + l.Time + (l.Note is { } note ? " | " + note : "")));

    [Fact]
    public void Running_ShowsUsageAndWhatTheHubExpected()
    {
        var pc = Pc("""{"cpu_percent": 30, "jobs": {"j-1": {"cpus": 2.84, "memory": 3328599654, "cpu_limit": 6, "memory_limit": 8589934592}, "j-2": {"cpus": 9}}}""");
        var en = En.Details(Read(Open), pc);
        Assert.Equal("2.8 of 6 cores · 3.1 GB of 8 GB", en!.Usage);
        Assert.Equal("2,8 von 6 Kernen · 3,1 GB von 8 GB", De.Details(Read(Open), pc)!.Usage);
        Assert.Equal("""
            pc | expected 10 min
            laptop | about 12 min | Was busy
            box | no history | Was asleep
            mac | about 15 min | Too little memory
            vps | no history | Avoided by the job
            """.ReplaceLineEndings("\n"), Lines(en));
        Assert.True(en.Comparison[0].Own);
        Assert.Single(en.Comparison, l => l.Own);
    }

    [Fact]
    public void Finished_KeepsTheComparisonAndShowsTheRealTime()
    {
        var job = Read(Open) with { State = JobState.Succeeded, RunTime = TimeSpan.FromMinutes(9) };
        // Left over from its last sign of life: a finished job uses nothing.
        var details = De.Details(job, Pc("""{"jobs": {"j-1": {"cpus": 2}}}"""));
        Assert.Null(details!.Usage);
        Assert.StartsWith("pc | dauerte 9 Min.\nlaptop | etwa 12 Min. | War belegt", Lines(details));
    }

    [Fact]
    public void OlderAgentsAndHubsLeaveOutTheirPart()
    {
        var job = Read("""{"id": "j-1", "state": "running", "device": "pc", "spec": {}}""");
        Assert.Null(En.Details(job, Pc("{}")));
        Assert.Null(En.Details(job, null));
        var usage = En.Details(job, Pc("""{"jobs": {"j-1": {"cpus": 0.46, "memory": 536870912}}}"""));
        Assert.Equal("0.5 cores · 512 MB", usage!.Usage);
        Assert.Empty(usage.Comparison);
        Assert.Null(En.Details(Read("""{"id": "j-1", "state": "queued", "spec": {}}"""), null));
        Assert.Empty(Pc("""{"jobs": []}""").Load.Jobs);
    }
}
