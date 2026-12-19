using System.Globalization;
using System.Net;
using System.Text;
using System.Text.RegularExpressions;
using PCN.Core.Display;
using PCN.Core.LocalApi;
using PCN.Core.Models;

namespace PCN.Core.Tests;

/// <summary>The nights the clocks change: every page that draws hours has to get through them.</summary>
public class ClockChangeTests
{
    private static TimeZoneInfo Zone(string id) => TimeZoneInfo.FindSystemTimeZoneById(id);

    [Theory]
    [InlineData("Europe/Berlin", "2026-10-25T00:30:00+02:00")]
    [InlineData("Europe/Berlin", "2026-10-25T02:30:00+01:00")]
    [InlineData("Europe/Berlin", "2026-10-25T05:00:00+01:00")]
    [InlineData("America/New_York", "2026-11-01T00:30:00-04:00")]
    public async Task TheNightClocksGoBackShowsEveryHourOnce(string zoneId, string at)
    {
        var zone = Zone(zoneId);
        var now = DateTimeOffset.Parse(at, CultureInfo.InvariantCulture);
        var day = PeriodRange.For(Period.Today, now, zone);
        // Before the fix this never returned: the ticks stood still in the repeated hour.
        var build = Task.Run(() => Timeline.Build([], [Make.Device("pc")], day.From, day.To, now, zone), TestContext.Current.CancellationToken);
        var t = await build.WaitAsync(TimeSpan.FromSeconds(3), TestContext.Current.CancellationToken);
        Assert.InRange(t.Ticks.Count, 3, 8);
        Assert.All(t.Ticks, tick => Assert.InRange(tick, t.Start, t.End));
        Assert.All(t.Ticks.Zip(t.Ticks.Skip(1)), pair => Assert.Equal(TimeSpan.FromHours(1), pair.Second - pair.First));
    }

    [Theory]
    [InlineData("2026-10-25T02:30:00+02:00", "2026-10-25T02:00:00+02:00", "2026-10-25T02:00:00+01:00")]
    [InlineData("2026-10-25T02:30:00+01:00", "2026-10-25T02:00:00+01:00", "2026-10-25T03:00:00+01:00")]
    [InlineData("2026-03-29T01:30:00+01:00", "2026-03-29T01:00:00+01:00", "2026-03-29T03:00:00+02:00")]
    public void FullHoursAroundAClockChange(string at, string floor, string ceil)
    {
        var t = DateTimeOffset.Parse(at, CultureInfo.InvariantCulture);
        Assert.Equal(DateTimeOffset.Parse(floor, CultureInfo.InvariantCulture), Zones.FloorHour(t, PeriodTests.Berlin));
        Assert.Equal(DateTimeOffset.Parse(ceil, CultureInfo.InvariantCulture), Zones.CeilHour(t, PeriodTests.Berlin));
    }

    [Fact]
    public void TheDayAfterTheClocksWentBackIsComparedByTheClock()
    {
        // Monday at noon; Sunday had 25 hours, so "up to the same time" is noon by the clock, not 12 hours in.
        var r = PeriodRange.For(Period.Today, new DateTimeOffset(2026, 10, 26, 12, 0, 0, TimeSpan.FromHours(1)), PeriodTests.Berlin);
        Assert.Equal(new DateTimeOffset(2026, 10, 25, 0, 0, 0, TimeSpan.FromHours(2)), r.PreviousFrom);
        Assert.Equal(new DateTimeOffset(2026, 10, 25, 12, 0, 0, TimeSpan.FromHours(1)), r.PreviousTo);
    }
}

public class LatestTests
{
    [Fact]
    public void OnlyTheNewestLoadIsShown()
    {
        var latest = new Latest();
        var month = latest.Next();
        var week = latest.Next();
        Assert.False(latest.IsCurrent(month));
        Assert.True(latest.IsCurrent(week));
    }
}

public class SettingChangeTests
{
    /// <summary>Like WinUI's switch: setting the value from code raises the change event as well.</summary>
    private sealed class Switch
    {
        private bool on;
        public event Action<bool>? Toggled;

        public bool IsOn
        {
            get => on;
            set
            {
                if (on == value) return;
                on = value;
                Toggled?.Invoke(value);
            }
        }
    }

    [Fact]
    public async Task ARefusedChangeIsPutBackWithoutSendingAgain()
    {
        var change = new AgentChange();
        var control = new Switch();
        var sent = 0;
        BackendException? problem = null;
        var pending = new List<Task>();
        control.Toggled += on => pending.Add(change.SendAsync(
            () =>
            {
                sent++;
                throw new BackendException(BackendErrorKind.HubUnreachable, "hub down");
            },
            () => control.IsOn = !on,
            e => problem = e));

        control.IsOn = true;
        await Task.WhenAll(pending.ToArray());

        Assert.Equal(1, sent);
        Assert.False(control.IsOn);
        Assert.NotNull(problem);
    }

    [Fact]
    public async Task AnAcceptedChangeClearsTheProblem()
    {
        var change = new AgentChange();
        BackendException? problem = new(BackendErrorKind.Server, "old");
        await change.SendAsync(() => Task.CompletedTask, () => throw new InvalidOperationException("nothing to put back"), e => problem = e);
        Assert.Null(problem);
    }

    private static Texts For(string language) => new(new ReswStrings(language), CultureInfo.GetCultureInfo(language));

    private static BackendException Refused(string field, string message) =>
        BackendException.FromStatus(400, Encoding.UTF8.GetBytes(
            $$$"""{"code": "bad_request", "message": "invalid settings", "fields": {"{{{field}}}": "{{{message}}}"}}"""));

    [Theory]
    [InlineData("en-US", "limits.cpus", "must be from 1 to 10", "Not saved: must be from 1 to 10")]
    [InlineData("de-DE", "limits.cpus", "must be from 1 to 10", "Nicht gespeichert: erlaubt sind 1 bis 10")]
    [InlineData("de-DE", "cache_limit", "must be at least 2.0 GiB", "Nicht gespeichert: mindestens 2 GB")]
    [InlineData("de-DE", "limits.memory", "must be at most 14.0 GiB, 2.0 GiB less than the 16.0 GiB this device has",
        "Nicht gespeichert: höchstens 14 GB, 2 GB weniger als die 16 GB dieses Geräts")]
    [InlineData("de-DE", "limits.gpu", "no GPU found on this device", "Nicht gespeichert: auf diesem Gerät gibt es keine GPU")]
    [InlineData("de-DE", "while_active", "must be one of full, gentle", "Nicht gespeichert: erlaubt sind nur full, gentle")]
    [InlineData("de-DE", "cache_limit", "something new", "Nicht gespeichert: Something new")]
    public void TheAgentsReasonForTheFieldIsShown(string language, string field, string message, string expected) =>
        Assert.Equal(expected, For(language).SettingRefused(Refused(field, message), field));

    [Fact]
    public void WithoutAMessageForTheFieldTheGeneralReasonIsShown()
    {
        var texts = For("en-US");
        Assert.Equal("Not saved: The agent did not accept this value.", texts.SettingRefused(Refused("limits.cpus", "x"), "cache_limit"));
        Assert.Equal("Not saved: " + texts[TextKeys.LoadHubUnreachable],
            texts.SettingRefused(new BackendException(BackendErrorKind.HubUnreachable, "down"), "limits.cpus"));
    }
}

public class LogBufferTests
{
    [Fact]
    public void ManyPiecesAreDrawnOnceAndOnlyTheEndIsKept()
    {
        var log = new LogBuffer(1000);
        for (var i = 0; i < 5000; i++) log.Append($"line {i}\n");
        var text = log.Take();
        Assert.NotNull(text);
        Assert.InRange(text!.Length, 1, 1000);
        Assert.StartsWith("line ", text);
        Assert.EndsWith("line 4999\n", text);
        Assert.Null(log.Take());
    }

    [Fact]
    public void ALineLongerThanTheLimitIsCut()
    {
        var log = new LogBuffer(1000);
        log.Append(new string('x', 3000));
        Assert.Equal(1000, log.Take()!.Length);
        log.Append("y");
        Assert.EndsWith("xy", log.Take());
    }

    [Fact]
    public void AnEmptyLogStaysEmpty()
    {
        var log = new LogBuffer(1000);
        Assert.Null(log.Take());
        Assert.True(log.IsEmpty);
    }
}

public class WholeQueueTests
{
    private static string JobJson(int i, string state) =>
        $$"""{"id": "j{{i:0000}}", "state": "{{state}}", "spec": {"project": "p", "name": "n{{i}}"}, "created": "2026-12-18T10:{{i / 60 % 60:00}}:{{i % 60:00}}Z"}""";

    [Fact]
    public async Task TheWholeQueueIsReadNotOnlyTheNewestHundred()
    {
        using var dir = new TempDir();
        var queued = Enumerable.Range(0, 150).Select(i => JobJson(i, "queued")).ToList();
        var handler = new StubHandler(request => request.RequestUri!.Query.Contains("state=")
            ? StubHandler.Json("[" + string.Join(",", queued) + "]")
            : StubHandler.Json("[" + string.Join(",", queued.Skip(50).Concat([JobJson(900, "succeeded")])) + "]"));
        using var client = new LocalApiClient(dir.WriteConfig("http://127.0.0.1:7444", new string('a', 64)), handler);

        var jobs = await client.GetJobsAsync(TestContext.Current.CancellationToken);

        Assert.Equal(150, jobs.Count(j => j.State == JobState.Queued));
        Assert.Single(jobs, j => j.State == JobState.Succeeded);
        Assert.Equal(151, jobs.Select(j => j.Id).Distinct().Count());
        Assert.Contains(handler.Requests, r => r.Uri.Query == "?state=queued,assigned,running&limit=1000");
    }
}

/// <summary>Every reason code docs/api.md lists has a text; the list is read from the document.</summary>
public class DocumentedReasonTests
{
    private static IEnumerable<string> DocumentedCodes()
    {
        var dir = new DirectoryInfo(AppContext.BaseDirectory);
        while (dir is not null && !File.Exists(Path.Combine(dir.FullName, "docs", "api.md"))) dir = dir.Parent;
        Assert.NotNull(dir);
        var lines = File.ReadAllLines(Path.Combine(dir!.FullName, "docs", "api.md"))
            .SkipWhile(l => l != "### Reason codes").TakeWhile(l => !l.StartsWith("## ", StringComparison.Ordinal))
            .Where(l => l.StartsWith("- ", StringComparison.Ordinal));
        foreach (var line in lines)
        {
            // Arguments stand in parentheses, and "each with ..." names an argument too.
            var codes = Regex.Replace(line.Split(", each with")[0], @"\([^)]*\)", "");
            foreach (Match m in Regex.Matches(codes, "`([a-z_]+)`")) yield return m.Groups[1].Value;
        }
    }

    [Theory]
    [InlineData("en-US")]
    [InlineData("de-DE")]
    public void EveryDocumentedCodeHasAText(string language)
    {
        var codes = DocumentedCodes().Distinct().ToList();
        Assert.True(codes.Count >= 25, string.Join(" ", codes));
        var texts = new Texts(new ReswStrings(language), CultureInfo.GetCultureInfo(language));
        foreach (var code in codes)
        {
            var reason = new Reason(code, new Dictionary<string, string>
            {
                ["name"] = "train.py", ["percent"] = "93", ["free"] = "1.5 GiB", ["need"] = "4.0 GiB", ["runtime"] = "docker",
                ["runs"] = "5", ["kind"] = "tests", ["text"] = "odd",
            });
            var text = texts.Reason(reason, "FALLBACK");
            Assert.False(text == "FALLBACK" || text.Contains('{') || text.StartsWith("Code_", StringComparison.Ordinal), $"{language} {code}: {text}");
        }
    }
}

/// <summary>What the hub says when it refuses a change, in words instead of a status number.</summary>
public class ErrorCodeTests
{
    private static Texts For(string language) => new(new ReswStrings(language), CultureInfo.GetCultureInfo(language));

    private static BackendException Error(int status, string code) =>
        BackendException.FromStatus(status, Encoding.UTF8.GetBytes($$"""{"code":"{{code}}","message":"anything"}"""));

    [Theory]
    [InlineData("en-US", 409, "not_wakeable", "No Wake-on-LAN address is known for this device.")]
    [InlineData("de-DE", 409, "not_wakeable", "Für dieses Gerät ist keine Wake-on-LAN-Adresse bekannt.")]
    [InlineData("en-US", 409, "busy", "Not while a job is running; try again when it's done.")]
    [InlineData("de-DE", 409, "busy", "Nicht, während ein Job läuft; bitte danach noch einmal versuchen.")]
    [InlineData("en-US", 403, "forbidden", "This PC isn't allowed to do that.")]
    [InlineData("de-DE", 403, "forbidden", "Das darf dieser PC nicht.")]
    [InlineData("en-US", 404, "not_found", "It's no longer there.")]
    [InlineData("de-DE", 404, "not_found", "Das gibt es nicht mehr.")]
    [InlineData("en-US", 409, "conflict", "That isn't possible right now.")]
    [InlineData("de-DE", 409, "conflict", "Das geht gerade nicht.")]
    public void KnownCodesAreToldInWords(string language, int status, string code, string expected) =>
        Assert.Equal(expected, For(language).LoadProblem(Error(status, code)));

    [Fact]
    public void ARefusedWakeSaysWhy() =>
        Assert.Equal("Not saved: No Wake-on-LAN address is known for this device.",
            For("en-US").SettingRefused(Error(409, "not_wakeable"), "auto"));

    [Fact]
    public void AMissingRouteStillMeansAnOlderAgent() =>
        Assert.Equal("This agent version can't do this yet.",
            For("en-US").LoadProblem(BackendException.FromStatus(404, "404 page not found\n"u8.ToArray())));
}
