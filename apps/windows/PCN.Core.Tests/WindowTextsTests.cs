using System.Globalization;
using PCN.Core.Display;
using PCN.Core.LocalApi;
using PCN.Core.Models;
using PCN.Core.State;

namespace PCN.Core.Tests;

public class WindowTextsTests
{
    private static Texts For(string language) =>
        new(new ReswStrings(language), CultureInfo.GetCultureInfo(language), PeriodTests.Berlin);

    private static Reason R(string code, params (string, string)[] args) => new(code, args.ToDictionary(a => a.Item1, a => a.Item2));

    [Fact]
    public void BlockedDevicesAndWaitingJobsUseTheCode()
    {
        var device = Make.Device("pc") with { Blocked = "GPU busy (93 %)", BlockedReason = R("gpu_busy", ("percent", "93")) };
        Assert.Equal("GPU ausgelastet (93 %)", For("de-DE").DeviceStatus(device, NetworkState.Initial, Make.Now));
        var job = Make.Job("q", JobState.Queued) with { Waiting = "no device has a GPU", WaitingReason = R("no_gpu") };
        Assert.Equal("Keine Grafikkarte", For("de-DE").WaitingReason(job));
        Assert.Null(For("de-DE").WaitingReason(Make.Job("q2", JobState.Queued)));
    }

    [Fact]
    public void EstimateReasonsUseTheCode()
    {
        var job = Make.Job("q", JobState.Queued) with
        {
            Estimates = [new DeviceEstimate { Device = "vps", Eligible = false, Reason = "no GPU", ReasonCode = R("no_gpu") }],
        };
        Assert.Equal("vps: Keine Grafikkarte", For("de-DE").JobEstimateReasons(job));
    }

    [Theory]
    [InlineData("en-US", JobState.Succeeded, "Done")]
    [InlineData("de-DE", JobState.Failed, "Fehlgeschlagen")]
    [InlineData("de-DE", JobState.TimedOut, "Zeit überschritten")]
    public void StatesHaveNames(string language, JobState state, string name) =>
        Assert.Equal(name, For(language).StateName(state));

    [Theory]
    [InlineData("de-DE", 3, Period.Today, "+3 zu gestern")]
    [InlineData("de-DE", -2, Period.Week, "−2 zur Vorwoche")]
    [InlineData("en-US", 0, Period.Month, "±0 vs. last month")]
    public void DeltasCarryASign(string language, int delta, Period period, string text) =>
        Assert.Equal(text, For(language).Delta(delta, period));

    [Fact]
    public void BarsAreLabelledByHourOrWeekday()
    {
        var de = For("de-DE");
        var monday = new DateTimeOffset(2026, 12, 14, 0, 0, 0, TimeSpan.FromHours(1));
        Assert.Equal("Mo", de.BarLabel(monday, StatsBucket.Day));
        Assert.Equal("14", de.BarLabel(monday.AddHours(14), StatsBucket.Hour));
        Assert.Equal("Mon", For("en-US").BarLabel(monday, StatsBucket.Day));
    }

    [Fact]
    public void MonthBarsShowTheDay() =>
        Assert.Equal("7", For("de-DE").BarLabel(new DateTimeOffset(2026, 12, 7, 0, 0, 0, TimeSpan.FromHours(1)), StatsBucket.Day, month: true));

    [Fact]
    public void StartTimesShowDateAndTime()
    {
        var t = new DateTimeOffset(2026, 12, 18, 13, 32, 0, TimeSpan.Zero);
        Assert.Equal("18.12.2026 14:32", For("de-DE").DateAndTime(t));
        Assert.Equal("18.12. 14:32", For("de-DE").DateAndTime(t, t));
        Assert.Equal("18.12.2026 14:32", For("de-DE").DateAndTime(t, t.AddYears(1)));
        Assert.Equal("12/18 2:32 PM", For("en-US").DateAndTime(t, t).Replace('\u202f', ' '));
        Assert.Equal("GPU ausgelastet", Texts.Brief("GPU ausgelastet (93 %)"));
        Assert.Equal("(Pause)", Texts.Brief("(Pause)"));
    }

    [Fact]
    public void AFinishTimeNamesTheDayWhenItWasNotToday()
    {
        var now = new DateTimeOffset(2026, 12, 19, 1, 30, 0, TimeSpan.Zero);
        Assert.Equal("01:15", For("de-DE").FinishedAt(new DateTimeOffset(2026, 12, 19, 0, 15, 0, TimeSpan.Zero), now));
        Assert.Equal("18.12. 23:15", For("de-DE").FinishedAt(new DateTimeOffset(2026, 12, 18, 22, 15, 0, TimeSpan.Zero), now));
    }

    [Fact]
    public void LoadProblemsAreToldInPlainWords()
    {
        var de = For("de-DE");
        Assert.Equal("Der Hub ist gerade nicht erreichbar.",
            de.LoadProblem(BackendException.FromStatus(502, "{\"code\":\"hub_unreachable\",\"message\":\"no route\"}"u8.ToArray())));
        Assert.Equal("Der pcn-Agent auf diesem PC antwortet nicht.",
            de.LoadProblem(new BackendException(BackendErrorKind.AgentUnreachable, "refused")));
        Assert.Equal("Der pcn-Agent auf diesem PC antwortet nicht.", de.LoadProblem(new HttpRequestException("refused")));
        Assert.Equal("Der Agent meldet einen Fehler (500).",
            de.LoadProblem(BackendException.FromStatus(500, "{\"code\":\"internal\",\"message\":\"boom\"}"u8.ToArray())));
        Assert.Equal("Der Agent hat den Wert nicht angenommen.",
            de.LoadProblem(BackendException.FromStatus(400, "{\"code\":\"bad_request\",\"message\":\"settings out of bounds\",\"fields\":{\"limits.cpus\":\"must be from 1 to 12\"}}"u8.ToArray())));
        Assert.Equal("This agent version can't do this yet.",
            For("en-US").LoadProblem(BackendException.FromStatus(404, ReadOnlyMemory<byte>.Empty)));
    }
}
