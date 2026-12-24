using System.Globalization;
using PCN.Core.Display;
using PCN.Core.Models;
using PCN.Core.State;
using PCN.Core.Wire;
using System.Text.Json;

namespace PCN.Core.Tests;

public class ForecastTests
{
    private static readonly Texts De = new(new ReswStrings("de-DE"), CultureInfo.GetCultureInfo("de-DE"), PeriodTests.Berlin);
    private static readonly Texts En = new(new ReswStrings("en-US"), CultureInfo.GetCultureInfo("en-US"), PeriodTests.Berlin);

    private static TimeSpan Min(double minutes) => TimeSpan.FromMinutes(minutes);

    private static RunFactor Factor(string code, double minutes, params (string, string)[] args) =>
        new(code, args.ToDictionary(a => a.Item1, a => a.Item2), Min(minutes));

    private static DeviceEstimate Slowed(string device) => new()
    {
        Device = device, Eligible = true, Run = Min(12), Usual = Min(8), Finish = Min(12),
        Factors = [Factor("other_programs", 4.2, ("percent", "60")), Factor("condition", -0.2, ("sensor", "cpu_temp"))],
    };

    private static Job Running(DeviceEstimate estimate) => Make.Job("r", JobState.Running, "pc", startedMin: -10, forecast: Min(8)) with
    {
        Estimates = [estimate], Ends = Make.Now.AddMinutes(6), EndsLate = Make.Now.AddMinutes(20),
    };

    [Fact]
    public void ReadsWhatTheHubSays()
    {
        const string json = """
            {"id":"j-1","state":"running","device":"pc","started":"2026-12-24T10:00:00Z","waiting_device":"pc",
             "ends":"2026-12-24T10:12:00Z","ends_late":"2026-12-24T10:20:00Z",
             "uses":{"cpus":1.7,"memory":2684354560,"asks_cpus":4,"asks_memory":8589934592},
             "estimates":[{"device":"pc","eligible":true,"run":"12m0s","usual":"8m0s","cpus":2,"memory":4294967296,
               "factors":[{"code":"other_programs","args":{"percent":"60"},"extra":"4m0s"},{"code":"condition","extra":"-30s"},{"extra":"1s"}]}]}
            """;
        var job = WireFormat.ReadJob(JsonDocument.Parse(json).RootElement)!;
        Assert.Equal(("pc", new DateTimeOffset(2026, 12, 24, 10, 12, 0, TimeSpan.Zero)), (job.WaitingDevice, job.Ends));
        Assert.Equal(new JobNeeds(1.7, 5L << 29, 4, 8L << 30), job.Needs);
        var e = job.OwnEstimate!;
        Assert.Equal((Min(8), 2.0, 4L << 30, 2), (e.Usual, e.Cpus, e.Memory, e.Factors.Count));
        Assert.Equal((Min(4), "60", Min(-0.5)), (e.Factors[0].Extra, e.Factors[0].Args["percent"], e.Factors[1].Extra));
        var device = WireFormat.ReadDevice(JsonDocument.Parse("""{"name":"pc","busy_until":"2026-12-24T10:12:00Z"}""").RootElement)!;
        Assert.Equal(job.Ends, device.BusyUntil);
    }

    [Fact]
    public void ARunningJobGoesByWhatTheHubExpectsNow()
    {
        var job = Running(Slowed("pc"));
        var r = Now.Progress(job, Make.Now);
        Assert.Equal((0.625, Min(6), false), (r.Progress, r.Remaining, r.Overrun)); // longer than the first forecast, yet no guess
        Assert.Equal("fertig gegen 19:30 (+4 Min.)", De.DoneBy(r, Make.Now));
        Assert.Equal("fertig gegen 19:30", De.DoneBy(r, Make.Now, withDelay: false));
        Assert.Equal("10:00 · noch etwa 6 Min.\nSpätestens gegen 19:44\nÜblich 8 Min., +4 Min. durch andere Programme (60 %)", De.RunningNote(job, Make.Now));
        Assert.Equal("10:00 · about 6 min left\nBy 7:44 PM at the latest\nUsually 8 min, +4 min from other programs (60 %)".Replace(" PM", En.TimeOfDay(Make.Now)[^3..]), En.RunningNote(job, Make.Now));
        var over = Now.Progress(job with { Ends = Make.Now.AddMinutes(-1) }, Make.Now);
        Assert.Equal((1.0, true), (over.Progress, over.Overrun));
    }

    [Fact]
    public void WhatIsUsualNeedsNoWords()
    {
        var calm = Slowed("pc") with { Run = Min(8.4), Factors = [Factor("jobs_beside", 0.2, ("jobs", "1"))] };
        Assert.Equal("fertig gegen 19:30", De.DoneBy(Now.Progress(Running(calm), Make.Now), Make.Now));
        Assert.Equal("üblich 8 Min.", De.RunNote(calm));
        Assert.Equal("üblich 8 Min., +2 Min. durch einen weiteren Job daneben", De.RunNote(calm with { Factors = [Factor("jobs_beside", 2, ("jobs", "1"))] }));
        Assert.Equal("üblich 8 Min., −2 Min. durch 2 weitere Jobs daneben", De.RunNote(calm with { Factors = [Factor("jobs_beside", -2, ("jobs", "2"))] }));
        Assert.Equal("üblich 8 Min., +2 Min. durch new thing", De.RunNote(calm with { Factors = [Factor("new_thing", 2)] }));
        Assert.Null(De.RunNote(calm with { Usual = null }));
        Assert.Null(De.RunNote(calm with { BasisCode = new Reason("no_history", new Dictionary<string, string>()) }));
    }

    [Fact]
    public void AWaitingJobNamesTheDevice()
    {
        static Reason R(string code, params (string, string)[] args) => new(code, args.ToDictionary(a => a.Item1, a => a.Item2));
        string Why(Job job) => De.QueueReason(new QueuedJob(job, 1, null, false));
        var job = Make.Job("q", JobState.Queued) with { WaitingDevice = "pc", WaitingReason = R("busy"), Estimates = [new DeviceEstimate { Device = "pc", Eligible = true, Busy = true, Wait = Min(11.2) }] };
        Assert.Equal("Wartet auf pc, dran in etwa 12 Min.", Why(job));
        Assert.Equal("Wartet auf pc", Why(job with { Estimates = [] }));
        Assert.Equal("pc: Pausiert", Why(job with { WaitingReason = R("paused") }));
        Assert.Equal("pc wird geweckt", Why(job with { WaitingReason = R("waking", ("device", "pc")) }));
        Assert.Equal("Alle Geräte ausgelastet", Why(job with { WaitingDevice = null }));
        Assert.Equal("mac: Keine Umgebung „video“ für den Prozessor", Why(job with { WaitingDevice = "mac", WaitingReason = R("no_toolbox", ("toolbox", "video")) }));
    }

    [Fact]
    public void TheChoiceOfADeviceSaysWhatTheJobGetsThere()
    {
        var job = Make.Job("q", JobState.Queued);
        job = job with { Spec = job.Spec with { Cpus = 4, Memory = 6L << 30 } };
        Assert.Null(De.AssignForecast(job, new DeviceEstimate { Device = "pc", Eligible = true, Run = Min(8), Usual = Min(8) }));
        Assert.Equal("Üblich 8 Min., +4 Min. durch andere Programme (60 %).\nBekommt dort 4 GB statt 6 GB Arbeitsspeicher. Bisherige Läufe brauchten weniger.\nBekommt dort 2 statt 4 Kerne.",
            De.AssignForecast(job, Slowed("mac") with { Memory = 4L << 30, Cpus = 2 }));
        Assert.Null(De.AssignForecast(job, new DeviceEstimate { Device = "vps", Eligible = false, Memory = 1 }));
        var slow = new AssignOption("vps", AssignKind.Blocked, new DeviceEstimate { Device = "vps", ReasonCode = new Reason("too_slow", new Dictionary<string, string>()) }, null);
        Assert.Equal("Auf vps liefe der Job wahrscheinlich in sein Zeitlimit.", De.AssignHint(slow, null, false, new NetworkState(), Make.Now));
    }

    [Fact]
    public void AFullDeviceSaysWhenItHasRoom()
    {
        var device = Make.Device("pc") with { Running = ["r"], BusyUntil = Make.Now.AddMinutes(11.5) };
        var state = new NetworkState { Devices = [device], Jobs = [Running(Slowed("pc"))] };
        Assert.EndsWith(" · Platz für einen weiteren Job in etwa 12 Min.", De.DeviceStatusWithRoom(device, state, Make.Now));
        Assert.Equal(De.DeviceStatus(device, state, Make.Now), De.DeviceStatusWithRoom(device with { BusyUntil = null }, state, Make.Now));
    }

    [Fact]
    public void TheDetailsCompareNeedsAndUsualTime()
    {
        var job = Make.Job("d", JobState.Succeeded, "pc", startedMin: -20, finishedMin: -8) with
        {
            Comparison = [Slowed("pc")], Needs = new JobNeeds(1.7, 5L << 29, 4, 8L << 30),
        };
        var details = De.Details(job, null)!;
        Assert.Equal("1,7 von 4 Kernen · 2,5 GB von 8 GB", details.Needs);
        Assert.Equal("üblich 8 Min., +4 Min. durch andere Programme (60 %)", details.Comparison[0].Note);
        Assert.Equal("2,5 GB von 8 GB", De.Details(job with { Needs = new JobNeeds(0, 5L << 29, 4, 8L << 30) }, null)!.Needs);
    }

    [Fact]
    public void SaysWhenNoRunSucceeded()
    {
        Assert.Equal("5 Läufe hier, keiner erfolgreich", De.Reason(new Reason("runs_here", new Dictionary<string, string> { ["runs"] = "5", ["passed"] = "0" }), null));
    }
}
