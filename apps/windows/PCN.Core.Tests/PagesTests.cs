using System.Globalization;
using PCN.Core.Display;
using PCN.Core.Models;
using PCN.Core.State;
using PCN.Core.Wire;

namespace PCN.Core.Tests;

public class PeriodTests
{
    internal static readonly TimeZoneInfo Berlin = TimeZoneInfo.FindSystemTimeZoneById("Europe/Berlin");
    private static readonly TimeSpan Winter = TimeSpan.FromHours(1);

    private static DateTimeOffset At(int y, int mo, int d, int h = 0, int mi = 0, double offset = 1) =>
        new(y, mo, d, h, mi, 0, TimeSpan.FromHours(offset));

    [Fact]
    public void TodayRunsFromMidnightByHour()
    {
        var r = PeriodRange.For(Period.Today, At(2026, 12, 18, 19, 24), Berlin);
        Assert.Equal((At(2026, 12, 18), At(2026, 12, 19), StatsBucket.Hour), (r.From, r.To, r.Bucket));
        // Compared with yesterday up to the same time of day.
        Assert.Equal((At(2026, 12, 17), At(2026, 12, 17, 19, 24)), (r.PreviousFrom, r.PreviousTo));
    }

    [Fact]
    public void WeekStartsOnMonday()
    {
        var r = PeriodRange.For(Period.Week, At(2026, 12, 18, 19, 24), Berlin);
        Assert.Equal((At(2026, 12, 14), At(2026, 12, 21), StatsBucket.Day), (r.From, r.To, r.Bucket));
        Assert.Equal((At(2026, 12, 7), At(2026, 12, 11, 19, 24)), (r.PreviousFrom, r.PreviousTo));
    }

    [Fact]
    public void MonthComparesWithinTheShorterMonth()
    {
        var r = PeriodRange.For(Period.Month, At(2026, 3, 31, 10, 0, 2), Berlin);
        Assert.Equal((At(2026, 3, 1), At(2026, 4, 1, 0, 0, 2)), (r.From, r.To));
        Assert.Equal(At(2026, 2, 1), r.PreviousFrom);
        Assert.Equal(At(2026, 3, 1), r.PreviousTo);
    }

    [Fact]
    public void ADaylightSavingDayHas23Hours()
    {
        var r = PeriodRange.For(Period.Today, At(2026, 3, 29, 12, 0, 2), Berlin);
        Assert.Equal(At(2026, 3, 29), r.From);
        Assert.Equal(At(2026, 3, 30, 0, 0, 2), r.To);
        Assert.Equal(TimeSpan.FromHours(23), r.To - r.From);
        Assert.Equal(Winter, r.From.Offset);
    }

    [Fact]
    public void ZonesGoToTheHubAsIanaNames()
    {
        Assert.Equal("Europe/Berlin", Zones.Iana(Berlin));
        Assert.Equal("UTC", Zones.Iana(TimeZoneInfo.Utc));
    }
}

/// <summary>Builds jobs and devices for the page tests.</summary>
internal static class Make
{
    public static readonly DateTimeOffset Now = new(2026, 12, 18, 19, 24, 0, TimeSpan.FromHours(1));

    public static Device Device(string name, string? color = null, bool online = true, bool seen = true, double cpu = 0) => new()
    {
        Name = name,
        Roles = ["agent"],
        Color = color,
        Online = online,
        LastSeen = seen ? Now.AddMinutes(-1) : null,
        Load = new DeviceLoad { CpuPercent = cpu },
    };

    public static Job Job(string id, JobState state, string? device = null, string project = "web-shop", string name = "tests",
        double startedMin = double.NaN, double finishedMin = double.NaN, double createdMin = double.NaN,
        TimeSpan? forecast = null, TimeSpan? run = null, Reason? waiting = null) => new()
    {
        Id = id,
        State = state,
        Device = device,
        Spec = new JobSpec { Project = project, Name = name },
        Created = Now.AddMinutes(double.IsNaN(createdMin) ? (double.IsNaN(startedMin) ? -1 : startedMin - 0.5) : createdMin),
        Started = double.IsNaN(startedMin) ? null : Now.AddMinutes(startedMin),
        Finished = double.IsNaN(finishedMin) ? null : Now.AddMinutes(finishedMin),
        Forecast = forecast,
        RunTime = run,
        WaitingReason = waiting,
        Waiting = waiting?.Code,
    };
}

public class OverviewTests
{
    private static Stats Previous(int jobs) => new()
    {
        Totals = [new StatsRow { Key = "pc", Jobs = jobs, Succeeded = jobs }],
    };

    private static readonly IReadOnlyList<Device> Devices = [Make.Device("pc", "purple"), Make.Device("vps", "blue")];

    [Fact]
    public void FiguresComeFromTheTotals()
    {
        var stats = WireFormat.ParseStats(Fixture.Bytes("stats.json"));
        var o = Overview.Build(stats, Previous(4), [], Devices, Make.Now);
        Assert.Equal((7, 3), (o.Jobs.Count, o.Jobs.Delta));
        Assert.Equal(new TimeSpan(1, 54, 33), o.Compute.Total);
        Assert.Equal([("pc", "purple"), ("vps", "blue")], o.Compute.PerDevice.Select(d => (d.Device, d.Color)));
        Assert.Equal((6, 7, 1), (o.Success.Succeeded, o.Success.Counted, o.Success.Failed));
        Assert.Equal(TimeSpan.FromMinutes(85), o.Saved!.Time);
    }

    [Fact]
    public void SavedIsHiddenWithoutBaseline()
    {
        var o = Overview.Build(new Stats(), new Stats(), [], Devices, Make.Now);
        Assert.Null(o.Saved);
        Assert.Equal((0, 0), (o.Jobs.Count, o.Jobs.Delta));
        Assert.Equal((0, 0, 0), (o.Success.Succeeded, o.Success.Counted, o.Success.Failed));
    }

    [Fact]
    public void SavedIsHiddenWhenNothingWasSaved()
    {
        var none = new Stats { Saved = new SavedTime("vps", 4, TimeSpan.Zero) };
        Assert.Null(Overview.Build(none, new Stats(), [], Devices, Make.Now).Saved);
        var slower = new Stats { Saved = new SavedTime("vps", 4, TimeSpan.FromMinutes(-3)) };
        Assert.Null(Overview.Build(slower, new Stats(), [], Devices, Make.Now).Saved);
    }

    [Fact]
    public void ChartStacksComputeByDevice()
    {
        var stats = WireFormat.ParseStats(Fixture.Bytes("stats.json"));
        var o = Overview.Build(stats, new Stats(), [], Devices, new DateTimeOffset(2026, 12, 16, 12, 0, 0, TimeSpan.FromHours(1)));
        Assert.Equal(3, o.Chart.Bars.Count);
        Assert.Equal([("pc", TimeSpan.FromMinutes(40)), ("vps", TimeSpan.FromMinutes(12.5))],
            o.Chart.Bars[0].Segments.Select(s => (s.Device, s.Time)));
        Assert.Empty(o.Chart.Bars[1].Segments);
        Assert.Equal([false, false, true], o.Chart.Bars.Select(b => b.IsCurrent));
        Assert.Equal(new TimeSpan(1, 2, 3), o.Chart.Max);
    }

    [Fact]
    public void RunningJobShowsProgressFromTheForecast()
    {
        var job = Make.Job("r1", JobState.Running, "pc", startedMin: -10, forecast: TimeSpan.FromMinutes(16));
        var o = Overview.Build(new Stats(), new Stats(), [job], Devices, Make.Now);
        var r = Assert.Single(o.Running);
        Assert.Equal(0.625, r.Progress!.Value, 3);
        Assert.Equal(TimeSpan.FromMinutes(6), r.Remaining);
        Assert.False(r.Overrun);
        Assert.Equal("purple", r.Color);
    }

    [Fact]
    public void ALongJobStopsAtFullAndSaysSo()
    {
        var job = Make.Job("r1", JobState.Running, "pc", startedMin: -20, forecast: TimeSpan.FromMinutes(16));
        var r = Assert.Single(Overview.Build(new Stats(), new Stats(), [job], Devices, Make.Now).Running);
        Assert.Equal(1, r.Progress);
        Assert.True(r.Overrun);
        Assert.Null(r.Remaining);
    }

    [Fact]
    public void WithoutForecastThereIsNoProgress()
    {
        var job = Make.Job("r1", JobState.Running, "pc", startedMin: -20);
        var r = Assert.Single(Overview.Build(new Stats(), new Stats(), [job], Devices, Make.Now).Running);
        Assert.Null(r.Progress);
        Assert.False(r.Overrun);
    }

    [Fact]
    public void FiftyWaitingJobsShowTheNextTwo()
    {
        var queued = Enumerable.Range(0, 50)
            .Select(i => Make.Job($"q{i}", JobState.Queued, createdMin: -100 + i, waiting: new Reason("busy", new Dictionary<string, string>())))
            .Reverse().ToList();
        var o = Overview.Build(new Stats(), new Stats(), queued, Devices, Make.Now);
        Assert.Equal(["q0", "q1"], o.Next.Select(j => j.Id));
        Assert.Equal(50, o.Waiting);
        Assert.Empty(o.Running);
    }

    [Fact]
    public void RecentAreTheLastFourFinished()
    {
        var jobs = Enumerable.Range(1, 6)
            .Select(i => Make.Job($"f{i}", i == 3 ? JobState.Failed : JobState.Succeeded, "pc", startedMin: -100 + i * 10, finishedMin: -95 + i * 10))
            .Append(Make.Job("run", JobState.Running, "pc", startedMin: -1))
            .ToList();
        var o = Overview.Build(new Stats(), new Stats(), jobs, Devices, Make.Now);
        Assert.Equal(["f6", "f5", "f4", "f3"], o.Recent.Select(j => j.Id));
    }
}

public class TimelineTests
{
    private static readonly DateTimeOffset Day = new(2026, 12, 18, 0, 0, 0, TimeSpan.FromHours(1));

    [Fact]
    public void WindowCoversTheDaysActivityToTheNextHour()
    {
        var jobs = new[]
        {
            Make.Job("a", JobState.Succeeded, "pc", startedMin: -314, finishedMin: -284),
            Make.Job("b", JobState.Failed, "vps", startedMin: -60, finishedMin: -55),
            Make.Job("c", JobState.Running, "pc", startedMin: -6, forecast: TimeSpan.FromMinutes(16)),
        };
        var t = Timeline.Build(jobs, [Make.Device("pc", "purple"), Make.Device("vps", "blue")], Day, Day.AddDays(1), Make.Now, PeriodTests.Berlin);
        Assert.Equal(Day.AddHours(14), t.Start);
        Assert.Equal(Day.AddHours(20), t.End);
        Assert.Equal(Enumerable.Range(14, 7).Select(h => Day.AddHours(h)), t.Ticks);
        Assert.Equal(Make.Now, t.Now);
        Assert.Equal(["pc", "vps"], t.Rows.Select(r => r.Device));
        var running = t.Rows[0].Bars.Single(b => b.Job.Id == "c");
        Assert.Equal((Make.Now.AddMinutes(-6), Make.Now, Make.Now.AddMinutes(10)), (running.Start, running.End, running.ExpectedEnd));
        Assert.Null(t.Rows[1].Bars.Single().ExpectedEnd);
    }

    [Fact]
    public void AQuietDayShowsTheLastSixHours()
    {
        var t = Timeline.Build([], [Make.Device("pc")], Day, Day.AddDays(1), Make.Now, PeriodTests.Berlin);
        Assert.Equal((Day.AddHours(14), Day.AddHours(20)), (t.Start, t.End));
        Assert.Empty(t.Rows.Single().Bars);
    }

    [Fact]
    public void EarlyInTheDayTheWindowStartsAtMidnight()
    {
        var t = Timeline.Build([], [Make.Device("pc")], Day, Day.AddDays(1), Day.AddHours(3).AddMinutes(10), PeriodTests.Berlin);
        Assert.Equal((Day, Day.AddHours(6)), (t.Start, t.End));
    }

    [Fact]
    public void APastDayHasNoNowLine()
    {
        var yesterday = Day.AddDays(-1);
        var job = Make.Job("y", JobState.Succeeded, "pc", startedMin: -20 * 60, finishedMin: -20 * 60 + 30);
        var t = Timeline.Build([job], [Make.Device("pc")], yesterday, Day, Make.Now, PeriodTests.Berlin);
        Assert.Null(t.Now);
        Assert.True(t.Start <= job.Started && t.End >= job.Finished);
        Assert.True(t.End <= Day);
    }

    [Fact]
    public void DevicesThatWereNeverOnlineHaveNoRow()
    {
        var t = Timeline.Build([], [Make.Device("pc"), Make.Device("mac", online: false, seen: false)], Day, Day.AddDays(1), Make.Now, PeriodTests.Berlin);
        Assert.Equal(["pc"], t.Rows.Select(r => r.Device));
    }
}

public class SidebarTests
{
    private static NetworkState State(IReadOnlyList<Device> devices, IReadOnlyList<Job>? jobs = null) => NetworkState.Initial with
    {
        Connection = ConnectionState.Connected,
        ThisDevice = new LocalStatus { Device = "pc", HubReachable = true },
        Devices = devices,
        Jobs = jobs ?? [],
    };

    [Fact]
    public void ADeviceNeverOnlineIsNotSetUp()
    {
        var s = Sidebar.Build(State([Make.Device("pc", "purple"), Make.Device("mac", "teal", online: false, seen: false)]), LoadHistory.Empty, Make.Now);
        var mac = s.Devices.Single(d => d.Device.Name == "mac");
        Assert.Equal(DeviceShow.NotSetUp, mac.State);
        Assert.Null(mac.Load);
        Assert.All(mac.Curve, Assert.Null);
        Assert.Equal("mac", s.Devices.Last().Device.Name);
    }

    [Fact]
    public void ThisDeviceComesFirstAndCurvesKeepGaps()
    {
        var load = new LoadHistory(60, new Dictionary<string, IReadOnlyList<LoadPoint>>
        {
            ["pc"] = [new(Make.Now.AddMinutes(-3), 40), new(Make.Now.AddMinutes(-1), 56)],
        });
        var s = Sidebar.Build(State([Make.Device("alpha", "blue"), Make.Device("pc", "purple", cpu: 56)]), load, Make.Now);
        Assert.Equal(["pc", "alpha"], s.Devices.Select(d => d.Device.Name));
        var pc = s.Devices[0];
        Assert.True(pc.IsThisDevice);
        Assert.Equal(56, pc.Load);
        Assert.Equal(60, pc.Curve.Count);
        Assert.Equal([40.0, null, 56.0], pc.Curve.Skip(57).Take(3));
        Assert.Null(pc.Curve[0]);
    }

    [Fact]
    public void TheBadgeCountsWaitingJobs()
    {
        var jobs = new[] { Make.Job("q1", JobState.Queued), Make.Job("q2", JobState.Queued), Make.Job("r", JobState.Running, "pc", startedMin: -1) };
        Assert.Equal(2, Sidebar.Build(State([Make.Device("pc")], jobs), LoadHistory.Empty, Make.Now).Waiting);
    }
}

public class JobListTests
{
    [Fact]
    public void RunningJobsGroupByDeviceAndWaitingOnesComeLast()
    {
        var jobs = new List<Job>
        {
            Make.Job("r1", JobState.Running, "vps", startedMin: -2),
            Make.Job("r2", JobState.Running, "pc", startedMin: -3),
            Make.Job("a1", JobState.Assigned, "pc", startedMin: double.NaN, createdMin: -1),
            Make.Job("done", JobState.Succeeded, "pc", startedMin: -9, finishedMin: -8),
        };
        jobs.AddRange(Enumerable.Range(0, 50).Select(i => Make.Job($"q{i}", JobState.Queued, createdMin: -60 + i)));
        var groups = JobsPage.Build(jobs, [Make.Device("pc", "purple"), Make.Device("vps", "blue")]);
        Assert.Equal(["pc", "vps", null], groups.Select(g => g.Device));
        Assert.Equal(["r2", "a1"], groups[0].Jobs.Select(j => j.Id));
        Assert.Equal(50, groups[2].Jobs.Count);
        Assert.Equal("q0", groups[2].Jobs[0].Id);
    }
}

public class HistoryTests
{
    [Fact]
    public void FilterBecomesAQuery()
    {
        var q = new HistoryFilter("web-shop", "pc", JobState.Failed, HistoryRange.Week).ToQuery(Make.Now, PeriodTests.Berlin, "j-9", 50);
        Assert.Equal(("web-shop", "pc", JobState.Failed, "j-9", 50), (q.Project, q.Device, q.State, q.Before, q.Limit));
        Assert.Equal(new DateTimeOffset(2026, 12, 12, 0, 0, 0, TimeSpan.FromHours(1)), q.Since);
        Assert.Null(q.Until);
        Assert.Null(new HistoryFilter(null, null, null, HistoryRange.All).ToQuery(Make.Now, PeriodTests.Berlin, null, 50).Since);
    }

    [Fact]
    public void RowsUseTheRunTimeAndPagesContinueAfterTheLast()
    {
        var page = new[]
        {
            Make.Job("a", JobState.Succeeded, "pc", startedMin: -30, finishedMin: -10, run: TimeSpan.FromMinutes(18)),
            Make.Job("b", JobState.Failed, "pc", startedMin: -50, finishedMin: -45),
            Make.Job("c", JobState.Running, "pc", startedMin: -4),
        };
        var rows = HistoryPage.Rows(page, Make.Now);
        Assert.Equal([TimeSpan.FromMinutes(18), TimeSpan.FromMinutes(5), TimeSpan.FromMinutes(4)], rows.Select(r => r.Duration));
        Assert.Equal("c", HistoryPage.NextBefore(page, pageSize: 3));
        Assert.Null(HistoryPage.NextBefore(page, pageSize: 50));
    }

    private static readonly Texts De = new(new ReswStrings("de-DE"), System.Globalization.CultureInfo.GetCultureInfo("de-DE"), PeriodTests.Berlin);

    [Theory]
    [InlineData(1, 1, "1")]
    [InlineData(3, 7, "1 2 3 4 5 6 7")]
    [InlineData(1, 8, "1 2 3 4 5 - 8")]
    [InlineData(4, 12, "1 2 3 4 5 - 12")]
    [InlineData(5, 12, "1 - 4 5 6 - 12")]
    [InlineData(8, 12, "1 - 7 8 9 - 12")]
    [InlineData(9, 12, "1 - 8 9 10 11 12")]
    [InlineData(12, 12, "1 - 8 9 10 11 12")]
    public void PageNumbersKeepTheirPlace(int page, int count, string expected) =>
        Assert.Equal(expected, string.Join(" ", Pages.Numbers(page, count).Select(n => n?.ToString() ?? "-")));

    [Fact]
    public void PagesTellWhichRowsShow()
    {
        Assert.Equal((1, 1, 2, 8), (Pages.Count(0, 20), Pages.Count(20, 20), Pages.Count(21, 20), Pages.Count(147, 20)));
        Assert.Equal("21 bis 40 von 147", De.PageRange(2, 20, 147, more: false));
        Assert.Equal("141 bis 147 von 147", De.PageRange(8, 20, 147, more: false));
        Assert.Equal("981 bis 1.000 von mehr als 1.000", De.PageRange(50, 20, 1000, more: true));
    }

    [Fact]
    public void WithoutAJobThePageNamesTheLastOne()
    {
        var jobs = new[]
        {
            Make.Job("a", JobState.Failed, "pc", startedMin: -50, finishedMin: -45),
            Make.Job("b", JobState.Succeeded, "pc", startedMin: -30, finishedMin: -10),
        };
        Assert.Equal($"Zuletzt fertig: {Texts.JobName(jobs[1])}, vor 10 Min.", De.JobsNone(jobs, Make.Now));
        Assert.Equal("Starte einen mit pcn run, dann erscheint er hier.", De.JobsNone([], Make.Now));
    }

    [Theory]
    [InlineData("0.3.0", "0.3.0")]
    [InlineData("v0.3.0", "0.3.0")]
    [InlineData("0.3.0-4-g1a2b3c4", "0.3.0 (1a2b3c4)")]
    [InlineData("0.3.0-4-g1a2b3c4-dirty", "0.3.0 (1a2b3c4, dirty)")]
    [InlineData("0.3.0-dirty", "0.3.0 (dirty)")]
    [InlineData("6559c8c", "6559c8c")]
    [InlineData("dev", "dev")]
    public void VersionsReadAsPeopleSayThem(string built, string shown) => Assert.Equal(shown, Texts.Version(built));
}

public class ProjectsTests
{
    [Fact]
    public void ProjectsCompareDevicesByMedian()
    {
        var jobs = new[]
        {
            Make.Job("1", JobState.Succeeded, "pc", "web-shop", startedMin: -100, finishedMin: -90, run: TimeSpan.FromMinutes(8)),
            Make.Job("2", JobState.Succeeded, "pc", "web-shop", startedMin: -80, finishedMin: -70, run: TimeSpan.FromMinutes(10)),
            Make.Job("3", JobState.Succeeded, "pc", "web-shop", startedMin: -60, finishedMin: -50, run: TimeSpan.FromMinutes(12)),
            Make.Job("4", JobState.Succeeded, "vps", "web-shop", startedMin: -40, finishedMin: -20, run: TimeSpan.FromMinutes(20)),
            Make.Job("5", JobState.Failed, "vps", "web-shop", startedMin: -15, finishedMin: -14),
            Make.Job("6", JobState.Succeeded, "pc", "mobile-app", startedMin: -300, finishedMin: -200, run: TimeSpan.FromMinutes(100)),
            Make.Job("7", JobState.Cancelled, "pc", "mobile-app", startedMin: -190, finishedMin: -189),
        };
        var p = ProjectsPage.Build(jobs, [Make.Device("pc", "purple"), Make.Device("vps", "blue")]);
        Assert.Equal(["web-shop", "mobile-app"], p.Select(x => x.Project));
        var wp = p[0];
        Assert.Equal((4, 1), (wp.Succeeded, wp.Failed));
        Assert.Equal(0.8, wp.SuccessShare!.Value, 3);
        Assert.Equal([("pc", TimeSpan.FromMinutes(10)), ("vps", TimeSpan.FromMinutes(20))], wp.MedianByDevice.Select(d => (d.Device, d.Time)));
        Assert.Equal("pc", wp.Fastest);
        Assert.Equal(["5", "4", "3", "2", "1"], wp.LastRuns.Select(j => j.Id));
        Assert.Null(p[1].Fastest);
        Assert.Equal(1.0, p[1].SuccessShare);
    }

    [Fact]
    public void OnlyRunsOfTheSameJobAreCompared()
    {
        var jobs = new[]
        {
            Make.Job("1", JobState.Succeeded, "pc", name: "tests", startedMin: -100, finishedMin: -90, run: TimeSpan.FromMinutes(10)),
            Make.Job("2", JobState.Succeeded, "vps", name: "tests", startedMin: -80, finishedMin: -60, run: TimeSpan.FromMinutes(20)),
            Make.Job("3", JobState.Succeeded, "vps", name: "lint", startedMin: -50, finishedMin: -49, run: TimeSpan.FromSeconds(30)),
            Make.Job("4", JobState.Succeeded, "vps", name: "lint", startedMin: -40, finishedMin: -39, run: TimeSpan.FromSeconds(30)),
            Make.Job("5", JobState.Succeeded, "vps", name: "lint", startedMin: -30, finishedMin: -29, run: TimeSpan.FromSeconds(30)),
        };
        var p = Assert.Single(ProjectsPage.Build(jobs, []));
        Assert.Equal("tests", p.Compared);
        Assert.Equal(["pc", "vps"], p.MedianByDevice.Select(d => d.Device));
        Assert.Equal("pc", p.Fastest);
    }
}

public class ReasonTextsTests
{
    private static Texts For(string language) => new(new ReswStrings(language), CultureInfo.GetCultureInfo(language));

    private static Reason R(string code, params (string, string)[] args) => new(code, args.ToDictionary(a => a.Item1, a => a.Item2));

    [Fact]
    public void ArgumentsAreFilledIn()
    {
        Assert.Equal("GPU ausgelastet (93 %)", For("de-DE").Reason(R("gpu_busy", ("percent", "93")), null));
        Assert.Equal("train.py running", For("en-US").Reason(R("process", ("name", "train.py")), null));
        Assert.Equal("1 run here", For("en-US").Reason(R("runs_here", ("runs", "1")), null));
        Assert.Equal("5 Läufe hier, 40 % ausgelastet", For("de-DE").Reason(R("runs_here", ("runs", "5"), ("busy_percent", "40")), null));
        Assert.Equal("Speicher fast voll (1,5 GB frei, braucht 4 GB)", For("de-DE").Reason(R("disk_low", ("free", "1.5 GiB"), ("need", "4.0 GiB")), null));
    }

    [Fact]
    public void UnknownCodesShowTheHubsText()
    {
        Assert.Equal("Solar too low", For("de-DE").Reason(R("solar_low"), "solar too low"));
        Assert.Equal("Something odd", For("de-DE").Reason(R("other", ("text", "something odd")), "ignored"));
        Assert.Equal("Gaming", For("en-US").Reason(null, "gaming"));
        Assert.Equal("", For("en-US").Reason(null, null));
    }
}
