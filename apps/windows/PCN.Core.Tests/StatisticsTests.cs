using PCN.Core.Display;
using PCN.Core.Models;
using PCN.Core.Wire;

namespace PCN.Core.Tests;

/// <summary>The same cases as in the Mac app's StatisticsTests: both apps have to show the same.</summary>
public class StatisticsTests
{
    private static readonly TimeZoneInfo Berlin = PeriodTests.Berlin;
    private static readonly DateTimeOffset Now = At(2026, 12, 23, 19);
    private static readonly IReadOnlyList<Device> Devices = [Make.Device("mac", "green"), Make.Device("pc", "purple"), Make.Device("vps", "blue")];
    private static readonly Texts De = new(new ReswStrings("de-DE"), System.Globalization.CultureInfo.GetCultureInfo("de-DE"), Berlin);

    private static DateTimeOffset At(int y, int mo, int d, int h = 0, double offset = 1) => new(y, mo, d, h, 0, 0, TimeSpan.FromHours(offset));

    private static StatsRow Row(string key, int jobs, double seconds, int failed = 0) =>
        new() { Key = key, Jobs = jobs, Succeeded = jobs - failed, Failed = failed, Compute = TimeSpan.FromSeconds(seconds) };

    /// <summary>Days up to today, oldest first, with the rows of each.</summary>
    private static Stats Days(params StatsRow[][] days) => new()
    {
        To = At(2026, 12, 24),
        Buckets = days.Select((rows, i) => new StatsSlice(Zones.Instant(new DateTime(2026, 12, 23).AddDays(i - days.Length + 1), Berlin), rows)).ToList(),
        Totals = days.SelectMany(r => r).GroupBy(r => r.Key).OrderBy(g => g.Key, StringComparer.Ordinal).Select(g => new StatsRow
        {
            Key = g.Key,
            Jobs = g.Sum(r => r.Jobs),
            Succeeded = g.Sum(r => r.Succeeded),
            Failed = g.Sum(r => r.Failed),
            Compute = TimeSpan.FromSeconds(g.Sum(r => r.Compute.TotalSeconds)),
        }).ToList(),
    };

    private static StatisticsModel Build(StatisticsSpan span, Stats stats, IReadOnlyList<Device>? devices = null) =>
        Statistics.Build(span, stats, Stats.Empty, devices ?? Devices, Now, Berlin);

    [Fact]
    public void SpansEndWithTodayAndIncludeIt()
    {
        var week = Statistics.Query(StatisticsSpan.SevenDays, Now, Berlin, StatsGroup.Project);
        Assert.Equal(new StatsQuery(At(2026, 12, 17), At(2026, 12, 24), StatsBucket.Day, "Europe/Berlin", StatsGroup.Project), week);
        var today = Statistics.Query(StatisticsSpan.Today, Now, Berlin, StatsGroup.Device);
        Assert.Equal((At(2026, 12, 23), StatsBucket.Hour), (today.From, today.Bucket));
        // Three days around the night the clocks go forward: midnight stays midnight.
        var spring = Statistics.Query(StatisticsSpan.ThreeDays, At(2027, 3, 29, 12, 2), Berlin, StatsGroup.Device);
        Assert.Equal((At(2027, 3, 27), At(2027, 3, 30, 0, 2)), (spring.From, spring.To));
    }

    [Fact]
    public void EveryDeviceIsListedAlsoAnUnusedOne()
    {
        var m = Build(StatisticsSpan.ThreeDays, Days([Row("pc", 4, 3000), Row("vps", 1, 600)], [], [Row("pc", 2, 2400, failed: 1)]));
        Assert.Equal((7, TimeSpan.FromSeconds(6000)), (m.Jobs, m.Compute));
        Assert.Equal([("pc", 6, 2, 0.9, "purple"), ("vps", 1, 1, 0.1, "blue"), ("mac", 0, 0, 0, "green")],
            m.Devices.Select(d => (d.Name, d.Jobs, d.ActiveDays, d.Share, d.Color)));
        Assert.Equal((3, 2), (m.Days, m.ActiveDays));
        Assert.Equal((6, 1), (m.Success.Succeeded, m.Success.Failed));
        Assert.Equal(TimeSpan.FromHours(1), m.Busiest!.Total);
        Assert.Equal(BarUnit.Weekday, m.Unit);
        Assert.True(m.Chart.Bars[2].IsCurrent);
        Assert.Equal("an 2 von 3 Tagen", De.UsageDetail(m.Devices[0], m));
        Assert.Equal("nicht benutzt", De.UsageDetail(m.Devices[2], m));
        Assert.Equal("3,5 pro aktivem Tag", De.JobsDetail(m));
        Assert.Equal("Stärkster Tag: 21.12.2026, 1 Std.", De.Busiest(m));
        Assert.Equal("Rechenzeit der letzten 3 Tage", De.StatisticsTitle(m));
        Assert.Equal(["Heute", "3 Tage", "7 Tage", "30 Tage", "Gesamt"], Enum.GetValues<StatisticsSpan>().Select(De.SpanName));
    }

    [Fact]
    public void ACommandLineIsNoDevice()
    {
        var cli = Make.Device("vps-cli") with { Roles = ["submit"] };
        var m = Build(StatisticsSpan.SevenDays, Days([Row("pc", 1, 60), Row("vps-cli", 1, 0), Row("gone", 1, 5)]), [.. Devices, cli]);
        Assert.Equal(["pc", "gone", "mac", "vps"], m.Devices.Select(d => d.Name));
    }

    [Fact]
    public void AllBeginsWithTheFirstJob()
    {
        StatsRow[][] empty = Enumerable.Range(0, 300).Select(_ => Array.Empty<StatsRow>()).ToArray();
        var m = Build(StatisticsSpan.All, Days([.. empty, [Row("pc", 1, 60)], [], [Row("mac", 1, 30)]]));
        Assert.Equal((3, 2, BarUnit.Day), (m.Days, m.ActiveDays, m.Unit));
        Assert.Equal(At(2026, 12, 21), m.Since);
        Assert.Equal("Rechenzeit seit 21.12.2026", De.StatisticsTitle(m));
    }

    [Fact]
    public void ALongHistoryIsShownByWeekThenByMonth()
    {
        static StatsRow[][] Every(int days) => Enumerable.Range(0, days).Select(_ => new[] { Row("pc", 1, 60) }).ToArray();
        var weeks = Build(StatisticsSpan.All, Days(Every(60)));
        Assert.Equal(BarUnit.Week, weeks.Unit);
        Assert.Equal([60, 420, 420, 420, 420, 420, 420, 420, 420, 180], weeks.Chart.Bars.Select(b => b.Total.TotalSeconds));
        Assert.True(weeks.Chart.Bars[^1].IsCurrent);
        Assert.Equal("26.10.", De.BarLabel(weeks.Chart.Bars[1].Start, BarUnit.Week));
        Assert.Equal("ab 26.10.2026", De.BarSpan(weeks.Chart.Bars[1].Start, BarUnit.Week));
        var months = Build(StatisticsSpan.All, Days(Every(400)));
        Assert.Equal((BarUnit.Month, 14), (months.Unit, months.Chart.Bars.Count));
        Assert.Equal(1380, months.Chart.Bars[^1].Total.TotalSeconds);
        Assert.Equal("Dez", De.BarLabel(months.Chart.Bars[^1].Start, BarUnit.Month));
        Assert.Equal("Dezember 2026", De.BarSpan(months.Chart.Bars[^1].Start, BarUnit.Month));
    }

    [Fact]
    public void WithoutJobsNothingIsMadeUp()
    {
        foreach (var span in Enum.GetValues<StatisticsSpan>())
        {
            var m = Build(span, Stats.Empty);
            Assert.True(m is { Jobs: 0, Busiest: null, Saved: null, Since: null, Projects.Count: 0 });
            Assert.Equal(["mac", "pc", "vps"], m.Devices.Select(d => d.Name));
            Assert.Equal("noch keine Jobs", De.JobsDetail(m));
        }
    }

    [Fact]
    public async Task AllGoesBackUntilAYearWithoutJobs()
    {
        var asked = new List<StatsQuery>();
        Task<Stats> Ask(StatsQuery query)
        {
            asked.Add(query);
            return Task.FromResult(asked.Count > 2 ? Stats.Empty : new Stats
            {
                Totals = [Row("pc", asked.Count, 10)],
                Saved = new SavedTime("vps", 1, TimeSpan.FromSeconds(5)),
            });
        }
        var all = await Statistics.LoadAsync(Ask, StatisticsSpan.All, Now, Berlin, StatsGroup.Device);
        Assert.Equal((3, 20.0), (all.Totals.Single().Jobs, all.Totals.Single().Compute.TotalSeconds));
        Assert.Equal(TimeSpan.FromSeconds(10), all.Saved!.Time);
        Assert.Equal(3, asked.Count);
        Assert.Equal(asked[0].From, asked[1].To);
        Assert.Equal(asked[1].From, asked[2].To);
        Assert.All(asked, q => Assert.True(q.To - q.From <= TimeSpan.FromDays(366)));

        asked.Clear();
        await Statistics.LoadAsync(Ask, StatisticsSpan.SevenDays, Now, Berlin, StatsGroup.Device);
        Assert.Single(asked);
    }

    [Fact]
    public void TheBusiestPartOfADeviceCounts()
    {
        var device = WireFormat.ParseDevices("""
            [{"name": "mac", "online": true, "load": {"cpu_percent": 25, "sensors": {"gpu_percent": 100, "load1": 3.5}}}]
            """u8.ToArray()).Single();
        Assert.Equal((100, true), device.Load.Busiest);
        Assert.Equal("GPU 100 %", De.LoadLabel(device.Load));
        Assert.Equal("CPU 25 % · GPU 100 %", De.LoadDetail(device.Load));
        Assert.Equal("CPU 100 %", De.LoadLabel(device.Load with { CpuPercent = 100 }));
        Assert.Equal("CPU 25 %", De.LoadDetail(device.Load with { GpuPercent = null }));
    }

    [Fact]
    public void ABusyServerSaysWhy() =>
        Assert.Equal("CPU ausgelastet (93 %)", De.Reason(new Reason("cpu_busy", new Dictionary<string, string> { ["percent"] = "93" }), null));
}
