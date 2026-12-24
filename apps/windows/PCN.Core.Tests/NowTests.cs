using System.Globalization;
using PCN.Core.Display;
using PCN.Core.Models;
using PCN.Core.State;

namespace PCN.Core.Tests;

public class NowTests
{
    private static readonly TimeZoneInfo Berlin = PeriodTests.Berlin;
    private static readonly Texts De = new(new ReswStrings("de-DE"), CultureInfo.GetCultureInfo("de-DE"), Berlin);
    private static readonly Texts En = new(new ReswStrings("en-US"), CultureInfo.GetCultureInfo("en-US"), Berlin);

    internal static NetworkState State(params Job[] jobs) => NetworkState.Initial with
    {
        Connection = ConnectionState.Connected,
        ThisDevice = new LocalStatus { Device = "pc", HubReachable = true },
        Devices = [Make.Device("vps"), Make.Device("mac"), Make.Device("pc")],
        Jobs = jobs,
        LastHubUpdate = Make.Now,
    };

    private static NowModel Build(NetworkState state, IReadOnlyList<Job>? earlier = null, IReadOnlyCollection<string>? settled = null) =>
        Now.Build(state, earlier ?? [], complete: true, settled ?? [], Make.Now, Berlin);

    internal static Reason R(string code, params (string, string)[] args) => new(code, args.ToDictionary(a => a.Item1, a => a.Item2));

    [Fact]
    public void AQuietNetworkIsFine()
    {
        var state = State();
        var now = Build(state);
        Assert.Equal((Situation.Fine, 0, 0), (now.Situation, now.Running, now.Waiting));
        Assert.Equal("Alles in Ordnung", De.Headline(now, state));
        Assert.Equal("Gerade rechnet nichts.", De.Summary(now, state));
        Assert.Equal(["pc", "mac", "vps"], now.Devices.Select(d => d.Device.Name));
    }

    [Fact]
    public void TheSummaryCountsWhatRunsWaitsAndIsDone()
    {
        var state = State(
            Make.Job("r1", JobState.Running, "pc", startedMin: -3), Make.Job("r2", JobState.Running, "mac", startedMin: -2),
            Make.Job("q1", JobState.Queued));
        var earlier = new[]
        {
            Make.Job("d1", JobState.Succeeded, "pc", startedMin: -60, finishedMin: -50),
            // Started yesterday, done today; and one from yesterday.
            Make.Job("d2", JobState.Succeeded, "pc", startedMin: -20 * 60, finishedMin: -10 * 60),
            Make.Job("d3", JobState.Succeeded, "pc", startedMin: -30 * 60, finishedMin: -25 * 60),
        };
        var now = Build(state, earlier);
        Assert.Equal("2 Jobs rechnen, 1 wartet. Heute 2 fertig.", De.Summary(now, state));
        Assert.Equal("2 jobs are computing, 1 is waiting. 2 done today.", En.Summary(now, state));
        Assert.Equal("Alles in Ordnung", De.Headline(now, state));
        // Without all of today's jobs the count would be wrong.
        Assert.Equal("2 Jobs rechnen, 1 wartet.", De.Summary(Now.Build(state, earlier, false, [], Make.Now, Berlin), state));
        Assert.Equal("1 Job wartet.", De.Summary(Build(State(Make.Job("q", JobState.Queued))), State()));
    }

    [Fact]
    public void WithoutTheHubThePageSaysSo()
    {
        var state = State() with { ThisDevice = new LocalStatus { Device = "pc", HubReachable = false } };
        Assert.Equal(De.HeaderTitle(state), De.Headline(Build(state), state));
        Assert.Equal(De.HeaderSubtitle(state), De.Summary(Build(state), state));
        Assert.Equal("Erscheinen wieder, sobald der Hub erreichbar ist.", De.NoDevices(state));
        Assert.NotEqual(De.NoDevices(state), De.NoDevices(state with { Connection = ConnectionState.AgentUnreachable }));
        Assert.Equal(De[TextKeys.NoDevices], De.NoDevices(State()));
    }

    [Fact]
    public void AFailedJobStaysUntilItIsSettled()
    {
        var failed = Make.Job("f", JobState.Failed, "pc", startedMin: -30, finishedMin: -20) with { ExitCode = 2 };
        var state = State();
        var now = Build(state, [failed]);
        Assert.Equal(Situation.Failed, now.Situation);
        Assert.Equal("1 Job ist fehlgeschlagen", De.Headline(now, state));
        Assert.Equal("Fehlgeschlagen auf pc · vor 20 Min. · Exit-Code 2", De.FailureDetail(failed, Make.Now));
        Assert.Equal("Fehlgeschlagen auf pc · vor 20 Min. · vermutlich zu wenig Speicher",
            De.FailureDetail(failed with { ExitCode = 137 }, Make.Now)); // stopped by force
        Assert.Empty(Build(state, [failed], ["f"]).Failures);
        Assert.Empty(Build(state, [Make.Job("old", JobState.Failed, "pc", startedMin: -26 * 60, finishedMin: -25 * 60)]).Failures);
    }

    [Theory]
    [InlineData(JobState.Succeeded, 0)]
    [InlineData(JobState.Running, 0)]
    [InlineData(JobState.Queued, 0)]
    [InlineData(JobState.Cancelled, 1)]
    [InlineData(JobState.Failed, 1)]
    public void ALaterRunSettlesAFailure(JobState later, int open)
    {
        var jobs = new[]
        {
            Make.Job("f", JobState.Failed, "pc", startedMin: -30, finishedMin: -20),
            Make.Job("again", later, "pc", startedMin: -10, finishedMin: later.IsTerminal() ? -5 : double.NaN),
        };
        Assert.Equal(open, Build(State(jobs)).Failures.Count);
        // Another job of the project says nothing about this one.
        Assert.Single(Build(State([jobs[0], Make.Job("other", JobState.Succeeded, "pc", name: "lint", startedMin: -10, finishedMin: -5)])).Failures);
    }

    [Fact]
    public void ARunningJobShowsProgressFromTheForecast()
    {
        var job = Make.Job("r1", JobState.Running, "pc", startedMin: -10, forecast: TimeSpan.FromMinutes(16));
        var r = Assert.Single(Build(State(job)).Devices[0].Jobs);
        Assert.Equal(0.625, r.Progress!.Value, 3);
        Assert.Equal(TimeSpan.FromMinutes(6), r.Remaining);
        Assert.Equal("fertig gegen 19:30", De.DoneBy(r, Make.Now));

        var late = Now.Progress(job with { Forecast = TimeSpan.FromMinutes(5) }, Make.Now);
        Assert.Equal((1.0, true, null), (late.Progress, late.Overrun, late.Remaining));
        Assert.Null(De.DoneBy(late, Make.Now));
        Assert.Null(Now.Progress(job with { Forecast = null }, Make.Now).Progress);
    }

    [Fact]
    public void TheQueueHasTheOrderOfTheHub()
    {
        var state = State(
            Make.Job("late", JobState.Queued, createdMin: -5),
            Make.Job("early", JobState.Queued, createdMin: -9) with { Estimates = [Free("pc", 12), Free("mac", 5)] },
            Make.Job("first", JobState.Queued, createdMin: -1) with { Placement = new Placement { First = true } });
        var queue = Build(state).Queue;
        Assert.Equal([("first", 1), ("early", 2), ("late", 3)], queue.Select(q => (q.Job.Id, q.Number)));
        Assert.Equal(Make.Now.AddMinutes(5), queue[1].Finish);
        Assert.Null(queue[2].Finish);
        Assert.Equal("vorgezogen", De.PlacementNote(queue[0].Job));
        Assert.Null(De.PlacementNote(queue[1].Job));
    }

    [Fact]
    public void AJobThatFitsNoDeviceIsStuck()
    {
        var job = Make.Job("q", JobState.Queued) with { Estimates = [Out("pc", "no_gpu"), Out("mac", "no_gpu")], WaitingReason = R("no_gpu") };
        var state = State(job);
        var now = Build(state);
        Assert.Equal(Situation.Stuck, now.Situation);
        Assert.Equal("1 Job kann nirgends laufen", De.Headline(now, state));
        Assert.Equal("Kann nirgends laufen: Keine Grafikkarte", De.QueueReason(now.Queue[0]));
        var mixed = now.Queue[0] with { Job = job with { Estimates = [Out("pc", "no_gpu"), Out("mac", "arch")] } };
        Assert.StartsWith("Kann nirgends laufen: pc: Keine Grafikkarte, mac: ", De.QueueReason(mixed));

        // A device that is only paused, or could be forced, will take it one day.
        Assert.False(Now.IsStuck(job with { Estimates = [Out("pc", "no_gpu"), Out("mac", "paused")] }));
        Assert.False(Now.IsStuck(job with { Estimates = [Out("pc", "avoided") with { CanForce = true }] }));
        Assert.False(Now.IsStuck(job with { Estimates = [], WaitingReason = null }));
        // Bound to one device, only that one counts.
        Assert.True(Now.IsStuck(job with { Estimates = [Free("pc", 3), Out("mac", "no_gpu")], Placement = new Placement { Device = "mac" } }));
    }

    internal static DeviceEstimate Free(string device, double finish, double wait = 0) => new()
    {
        Device = device, Eligible = true, Busy = wait > 0, CanForce = wait > 0,
        Finish = TimeSpan.FromMinutes(finish), Wait = TimeSpan.FromMinutes(wait),
    };

    internal static DeviceEstimate Out(string device, string code) => new() { Device = device, Eligible = false, Reason = code, ReasonCode = R(code) };
}

public class AssignmentTests
{
    private static readonly Texts De = new(new ReswStrings("de-DE"), CultureInfo.GetCultureInfo("de-DE"), PeriodTests.Berlin);

    private static AssignModel Build(params DeviceEstimate[] estimates)
    {
        var job = Make.Job("q", JobState.Queued) with { Estimates = estimates };
        return Assignment.Build(job, NowTests.State(job));
    }

    private static string Detail(AssignOption option) => De.AssignDetail(option, NowTests.State(), Make.Now);

    [Fact]
    public void EachDeviceTellsWhenItWouldBeDone()
    {
        var model = Build(NowTests.Free("vps", 14), NowTests.Free("pc", 5, wait: 3), NowTests.Out("mac", "no_gpu"));
        Assert.Equal(["pc", "mac", "vps"], model.Options.Select(o => o.Device));
        Assert.Equal([AssignKind.Busy, AssignKind.Impossible, AssignKind.Free], model.Options.Select(o => o.Kind));
        Assert.Equal(["frei in 3 Min. · fertig in 5 Min.", "Keine Grafikkarte", "frei · fertig in 14 Min."], model.Options.Select(Detail));
        Assert.Equal("zurzeit pc, fertig in 5 Min.", De.AutomaticDetail(model));
        Assert.Equal([true, false, false], model.Options.Select(o => o.CanForce));
    }

    [Fact]
    public void TheButtonSaysWhatHappens()
    {
        var asleep = NowTests.Free("mac", 6) with { Wake = TimeSpan.FromMinutes(1) };
        var paused = NowTests.Out("vps", "paused") with { CanForce = true };
        var model = Build(NowTests.Free("pc", 5, wait: 3), asleep, paused);
        var (pc, mac, vps) = (model.Options[0], model.Options[1], model.Options[2]);
        Assert.Equal("Automatisch verteilen", De.AssignButton(null, false));
        Assert.Equal("Für pc vormerken", De.AssignButton(pc, false));
        Assert.Equal("Trotzdem auf pc starten", De.AssignButton(pc, true));
        Assert.Equal("mac wecken und starten", De.AssignButton(mac, false));
        Assert.Equal("Für vps vormerken", De.AssignButton(vps, false));
        Assert.Equal("Trotzdem auf vps starten", De.AssignButton(vps, true));

        string? Hint(AssignOption? o, bool force) => De.AssignHint(o, model.Best, force, NowTests.State(), Make.Now);
        Assert.Null(Hint(null, false));
        Assert.Null(Hint(pc, false));
        Assert.Equal("pc ist belegt. Die laufenden Jobs dort werden langsamer.", Hint(pc, true));
        Assert.Equal("Etwa 1 Min. später fertig als auf pc.", Hint(mac, false));
        Assert.Equal("vps nimmt gerade keine Jobs an (Pausiert). Der Job wartet so lange.", Hint(vps, false));
        Assert.Equal("vps nimmt gerade keine Jobs an (Pausiert). Dieser startet trotzdem.", Hint(vps, true));
    }

    [Fact]
    public void AJobBoundElsewhereShowsWhatTheDeviceDoes()
    {
        var model = Build(NowTests.Free("pc", 5), NowTests.Out("mac", "pinned_elsewhere"), NowTests.Out("vps", "pinned_elsewhere"));
        Assert.Equal([AssignKind.Free, AssignKind.Free, AssignKind.Free], model.Options.Select(o => o.Kind));
        Assert.Equal("Bereit", Detail(model.Options[1]));
    }
}

public class ExtensionTests
{
    private static readonly Texts De = new(new ReswStrings("de-DE"), CultureInfo.GetCultureInfo("de-DE"), PeriodTests.Berlin);

    private static DateTimeOffset At(int day, int hour, int minute = 0) => new(2026, 12, day, hour, minute, 0, TimeSpan.FromHours(1));

    [Theory]
    [InlineData(19, 24, "23:00|01:00|Morgen 07:00")]
    [InlineData(22, 45, "01:00|Morgen 07:00")]
    [InlineData(0, 10, "01:00|07:00|23:00")]
    [InlineData(6, 50, "23:00|01:00")]
    public void OffersTheTimesAhead(int hour, int minute, string expected)
    {
        var now = At(18, hour, minute);
        var offered = ExtensionTimes.Suggested(now, PeriodTests.Berlin);
        Assert.Equal(expected, string.Join("|", offered.Select(De.ExtensionTimeName)));
        Assert.All(offered, t => Assert.InRange(t.Until - now, TimeSpan.FromMinutes(30), TimeSpan.FromHours(24)));
    }

    [Fact]
    public void ATimeOfDayMeansTheNextOne()
    {
        Assert.Equal(At(18, 23), ExtensionTimes.Next(TimeSpan.FromHours(23), At(18, 19), PeriodTests.Berlin));
        Assert.Equal(At(19, 1), ExtensionTimes.Next(TimeSpan.FromHours(1), At(18, 19), PeriodTests.Berlin));
    }

    [Fact]
    public void TheExceptionSaysWhoSetItAndWhatComesAfter()
    {
        var device = Make.Device("pc") with { Extension = new Extension(At(19, 1), "mac", PauseMode.AfterJob) };
        Assert.Equal("Ausnahme bis 01:00, eingestellt auf mac", De.ExtensionNote(device, Make.Now));
        Assert.Equal("bis 01:00", De.ExtensionMark(device, Make.Now));
        Assert.Equal("Bis dahin hält keine Automation pc an. Danach macht pc den laufenden Job fertig und pausiert.", De.ExtendEffect(device, Make.Now));
        Assert.EndsWith("Danach pausiert pc wieder.", De.ExtendEffect(Make.Device("pc") with { Paused = PauseMode.Now }, Make.Now));
        Assert.Null(De.ExtensionNote(device, At(19, 1)));
    }
}
