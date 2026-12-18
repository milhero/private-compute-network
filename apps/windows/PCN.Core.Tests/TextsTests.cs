using System.Globalization;
using System.Reflection;
using System.Text.RegularExpressions;
using PCN.Core.Display;
using PCN.Core.Models;
using PCN.Core.State;

namespace PCN.Core.Tests;

public partial class TextsTests
{
    private static readonly Texts En = new(new ReswStrings("en-US"), new CultureInfo("en-US"), TimeZoneInfo.Utc);
    private static readonly Texts De = new(new ReswStrings("de-DE"), new CultureInfo("de-DE"), TimeZoneInfo.Utc);
    private static readonly DateTimeOffset Now = Fixture.Now;

    private static NetworkState Connected(LocalStatus? status = null, IReadOnlyList<Device>? devices = null, IReadOnlyList<Job>? jobs = null) =>
        NetworkState.Initial with
        {
            Connection = ConnectionState.Connected,
            ThisDevice = status ?? Fixture.Status(),
            Devices = devices ?? [],
            Jobs = jobs ?? [],
        };

    // MARK: Resources

    [Fact]
    public void Resources_EnglishAndGermanHaveExactlyTheKeysTheAppUses()
    {
        var used = typeof(TextKeys).GetFields(BindingFlags.Public | BindingFlags.Static)
            .Where(f => f.IsLiteral)
            .Select(f => (string)f.GetRawConstantValue()!)
            .ToHashSet();
        var en = new ReswStrings("en-US").Values;
        var de = new ReswStrings("de-DE").Values;

        Assert.Equal(used.Order(), en.Keys.Order());
        Assert.Equal(used.Order(), de.Keys.Order());
    }

    [Fact]
    public void Resources_GermanUsesTheSamePlaceholders()
    {
        var en = new ReswStrings("en-US").Values;
        var de = new ReswStrings("de-DE").Values;
        foreach (var (key, english) in en)
        {
            Assert.False(string.IsNullOrWhiteSpace(english), key);
            Assert.False(string.IsNullOrWhiteSpace(de[key]), key);
            Assert.True(Placeholders(english).SetEquals(Placeholders(de[key])), $"Placeholders differ for {key}.");
            // Every string must survive formatting with enough arguments.
            _ = string.Format(CultureInfo.InvariantCulture, english, "a", "b");
            _ = string.Format(CultureInfo.InvariantCulture, de[key], "a", "b");
        }
    }

    private static HashSet<string> Placeholders(string text) => Placeholder().Matches(text).Select(m => m.Value).ToHashSet();

    [GeneratedRegex(@"\{\d+\}")]
    private static partial Regex Placeholder();

    // MARK: Header

    [Theory]
    [InlineData(ConnectionState.Starting, "Connecting…", "Looking for the local agent.")]
    [InlineData(ConnectionState.NotConfigured, "No agent found", "pcn-agent in WSL is not running or not set up yet. This window updates by itself.")]
    [InlineData(ConnectionState.AgentUnreachable, "Agent not running", "Start pcn-agent in WSL. This window updates by itself.")]
    [InlineData(ConnectionState.Unauthorized, "Access denied", "The agent did not accept the token in local-api.json.")]
    [InlineData(ConnectionState.AgentError, "Agent not responding", "It sent an answer this app does not understand.")]
    public void Header_CalmMessagesForAgentProblems(ConnectionState connection, string title, string subtitle)
    {
        var state = NetworkState.Initial with { Connection = connection, ThisDevice = Fixture.Status() };
        Assert.Equal(title, En.HeaderTitle(state));
        Assert.Equal(subtitle, En.HeaderSubtitle(state));
    }

    [Fact]
    public void Header_German()
    {
        var state = NetworkState.Initial with { Connection = ConnectionState.NotConfigured };
        Assert.Equal("Kein Agent gefunden", De.HeaderTitle(state));
        Assert.StartsWith("pcn-agent in WSL läuft nicht", De.HeaderSubtitle(state));
        Assert.Equal("Rechnet", De.HeaderTitle(Connected()));
    }

    [Fact]
    public void Header_ComputingNamesTheJobs()
    {
        var job = Fixture.Status().Running[0];
        Assert.Equal("Computing", En.HeaderTitle(Connected()));
        Assert.Equal("api-tests · example", En.HeaderSubtitle(Connected()));

        var two = Fixture.Status() with { Running = [job, job with { Id = "j-2" }] };
        Assert.Equal("api-tests · example and 1 more", En.HeaderSubtitle(Connected(two)));
        Assert.Equal("api-tests · example und 1 weiterer", De.HeaderSubtitle(Connected(two)));

        var three = Fixture.Status() with { Running = [job, job with { Id = "j-2" }, job with { Id = "j-3" }] };
        Assert.Equal("api-tests · example and 2 more", En.HeaderSubtitle(Connected(three)));
        Assert.Equal("api-tests · example und 2 weitere", De.HeaderSubtitle(Connected(three)));
    }

    [Fact]
    public void Header_PausingAfterTheJob()
    {
        // The hub's list says "after-job" for this PC.
        var state = Connected(devices: Fixture.Devices(), jobs: Fixture.Jobs());
        Assert.Equal("Computing", En.HeaderTitle(state));
        Assert.Equal("Pauses after api-tests · example.", En.HeaderSubtitle(state));
        Assert.Equal("Pausiert nach api-tests · example.", De.HeaderSubtitle(state));
        Assert.Equal("Pauses after the current job.", En.PauseHint(state));
    }

    [Fact]
    public void Header_ReadyPausedBlocked()
    {
        var idle = Fixture.IdleStatus() with { HubReachable = true, Paused = PauseMode.Off };
        Assert.Equal("Ready", En.HeaderTitle(Connected(idle)));
        Assert.Equal("This PC is waiting for jobs.", En.HeaderSubtitle(Connected(idle)));

        Assert.Equal("Paused", En.HeaderTitle(Connected(idle with { Paused = PauseMode.Now })));
        Assert.Equal("Dieser PC nimmt keine neuen Jobs an.", De.HeaderSubtitle(Connected(idle with { Paused = PauseMode.Now })));

        var gaming = Connected(idle with { Blocked = "gaming" });
        Assert.Equal("Not taking jobs", En.HeaderTitle(gaming));
        Assert.Equal("Gaming", En.HeaderSubtitle(gaming));
        Assert.Equal("Spiel läuft", De.HeaderSubtitle(gaming));
    }

    [Fact]
    public void Header_HubUnreachableShowsTheLastUpdate()
    {
        var offline = Fixture.Status() with { HubReachable = false };
        Assert.Equal("Hub unreachable", En.HeaderTitle(Connected(offline)));
        Assert.Equal("Jobs already on this PC continue.", En.HeaderSubtitle(Connected(offline)));

        var known = Connected(offline) with { LastHubUpdate = Now };
        Assert.Equal("Letzter bekannter Stand von 21:18.", De.HeaderSubtitle(known));
        Assert.Contains("9:18", En.HeaderSubtitle(known));
        Assert.Equal("Needs the hub.", En.PauseHint(known));
    }

    [Fact]
    public void ToolTip_NamesTheApp()
    {
        Assert.Equal("Private Compute Network: Computing", En.ToolTip(Connected()));
        Assert.Equal("Private Compute Network: Agent läuft nicht", De.ToolTip(NetworkState.Initial with { Connection = ConnectionState.AgentUnreachable }));
    }

    // MARK: Devices

    [Fact]
    public void Devices_StatusLines()
    {
        var state = Connected(devices: Fixture.Devices(), jobs: Fixture.Jobs());
        Assert.Equal("2 of 4 online", En.DevicesSummary(state.Devices));
        Assert.Equal("2 von 4 online", De.DevicesSummary(state.Devices));

        Assert.Equal("api-tests · example", En.DeviceStatus(Fixture.Device("desktop-pc"), state, Now));
        Assert.Equal("Ready", En.DeviceStatus(Fixture.Device("macbook-pro"), state, Now));
        Assert.Equal("Offline · last seen 3 hr ago", En.DeviceStatus(Fixture.Device("workstation"), state, Now));
        Assert.Equal("Offline · zuletzt vor 3 Std.", De.DeviceStatus(Fixture.Device("workstation"), state, Now));
        Assert.Equal("Offline", En.DeviceStatus(Fixture.Device("vps"), state, Now));
        Assert.Equal("Paused", En.DeviceStatus(Fixture.Device("macbook-pro") with { Paused = PauseMode.Now }, state, Now));
        Assert.Equal("GPU busy (85%)", En.DeviceStatus(Fixture.Device("macbook-pro") with { Blocked = "GPU busy (85 %)" }, state, Now));

        Assert.Equal("CPU 88%", En.CpuLabel(Fixture.Device("desktop-pc")));
        Assert.Equal("CPU 88 %", De.CpuLabel(Fixture.Device("desktop-pc")));
    }

    [Theory]
    [InlineData("gaming", "Gaming", "Spiel läuft")]
    [InlineData("on battery", "On battery", "Im Akkubetrieb")]
    [InlineData("GPU busy (85 %)", "GPU busy (85%)", "GPU ausgelastet (85 %)")]
    [InlineData("train.py running", "train.py running", "train.py läuft")]
    [InlineData("thermal limit", "Thermal limit", "Thermal limit")]
    [InlineData("", "", "")]
    public void Reasons_KnownOnesAreTranslated(string reason, string english, string german)
    {
        Assert.Equal(english, En.Reason(reason));
        Assert.Equal(german, De.Reason(reason));
    }

    // MARK: Jobs

    [Fact]
    public void RunningJob_ClockLocationAndTimeLeft()
    {
        var job = Fixture.Job("j-abcdefghij"); // started 21:10:04, forecast 12 min, limit 30 min
        Assert.Equal("8:06", En.RunningJobClock(job, Now));
        Assert.Equal("example on desktop-pc", En.RunningJobLocation(job));
        Assert.Equal("example auf desktop-pc", De.RunningJobLocation(job));
        Assert.Equal("about 4 min left", En.RunningJobDetail(job, Now));
        Assert.Equal("noch etwa 4 Min.", De.RunningJobDetail(job, Now));

        // Past its forecast, only the limit is shown.
        Assert.Equal("limit 30 min", En.RunningJobDetail(job, Now.AddMinutes(10)));
        Assert.Equal("Limit 30 Min.", De.RunningJobDetail(job, Now.AddMinutes(10)));
        Assert.Null(En.RunningJobDetail(job with { Forecast = null, Spec = job.Spec with { Timeout = null } }, Now));
    }

    [Fact]
    public void RunningJob_NotStartedYet()
    {
        var job = Fixture.Job("j-shard00002");
        Assert.Equal("Preparing", En.RunningJobClock(job, Now));
        Assert.Equal("Wird vorbereitet", De.RunningJobClock(job, Now));
        Assert.Equal("e2e 2/4", Texts.JobTitle(job));
        Assert.Equal("limit 45 min", En.RunningJobDetail(job, Now)); // the forecast counts from the start
    }

    [Fact]
    public void QueuedJob_ProjectGpuAndWait()
    {
        var job = Fixture.Job("j-queued0001"); // created 21:20:00
        Assert.Equal("channel · needs a GPU", En.QueuedJobDetail(job));
        Assert.Equal("channel · braucht eine GPU", De.QueuedJobDetail(job));
        Assert.Equal("waiting 2 min", En.QueuedJobWaitLabel(job, Now.AddMinutes(4)));
        Assert.Equal("wartet seit 2 Min.", De.QueuedJobWaitLabel(job, Now.AddMinutes(4)));
        Assert.Equal("0 sec", En.QueuedJobWait(job, Now)); // clocks may disagree a little

        Assert.Equal("web", En.QueuedJobDetail(Fixture.Job("j-zyxwvutsrq")));
    }

    [Fact]
    public void MoreRows()
    {
        Assert.Equal("1 more", En.MoreRows(1));
        Assert.Equal("3 more", En.MoreRows(3));
        Assert.Equal("3 weitere", De.MoreRows(3));
    }

    // MARK: Pause and wake

    [Fact]
    public void PauseHint_RefusedChange() =>
        Assert.Equal("The agent did not accept the change.", En.PauseHint(Connected() with { PauseRequest = ActionState.Failed }));

    [Fact]
    public void WakeHints()
    {
        var state = Connected(devices: Fixture.Devices());
        var target = state.WakeTarget(null);
        Assert.Equal("Wake workstation", En.WakeTitle(target));
        Assert.Equal("workstation aufwecken", De.WakeTitle(target));
        Assert.Equal("Wake a device", En.WakeTitle(null));

        Assert.Equal("workstation is asleep.", En.WakeHint(state, target, Now));
        Assert.Equal("workstation schläft.", De.WakeHint(state, target, Now));
        Assert.Equal("Sending…", En.WakeHint(state with { WakeRequest = ActionState.Sending }, target, Now));
        Assert.Equal("Waking workstation…", En.WakeHint(state with { WakeRequest = ActionState.DoneAt(Now) }, target, Now.AddSeconds(30)));
        Assert.Equal("workstation is asleep.", En.WakeHint(state with { WakeRequest = ActionState.DoneAt(Now) }, target, Now.AddMinutes(5)));
        Assert.Equal("Could not wake workstation.", En.WakeHint(state with { WakeRequest = ActionState.Failed }, target, Now));
        Assert.Equal("workstation is awake.", En.WakeHint(state, target! with { Online = true }, Now));
        Assert.Equal("No device to wake. Set one up with pcn wake.", En.WakeHint(state, null, Now));
        Assert.Equal("Not supported by this agent yet.", En.WakeHint(state with { WakeUnavailable = true }, target, Now));
        Assert.Equal("Needs the hub.", En.WakeHint(state with { ThisDevice = Fixture.IdleStatus() }, target, Now));
    }

    // MARK: Settings and notifications

    [Fact]
    public void AgentInfo_VersionAndCache()
    {
        Assert.Equal("desktop-pc · agent 0.2.0 · cache 3.2 GB of 20 GB", En.AgentInfo(Fixture.Status()));
        Assert.Equal("desktop-pc · Agent 0.2.0 · Cache 3,2 GB von 20 GB", De.AgentInfo(Fixture.Status()));
        Assert.Equal("desktop-pc · agent 0.2.0", En.AgentInfo(Fixture.IdleStatus()));
    }

    [Fact]
    public void Notifications_TitleAndBody()
    {
        var failed = Fixture.Job("j-zyxwvutsrq");
        Assert.Equal(("build failed", "web · vps · 4:00 · exit code 2"), En.Notification(failed, Now));
        Assert.Equal(("build ist fehlgeschlagen", "web · vps · 4:00 · Exit-Code 2"), De.Notification(failed, Now));

        var done = failed with { State = JobState.Succeeded, ExitCode = 0 };
        Assert.Equal(("build finished", "web · vps · 4:00"), En.Notification(done, Now));
        Assert.Equal("build timed out", En.Notification(failed with { State = JobState.TimedOut }, Now).Title);
        Assert.Equal("build ging verloren", De.Notification(failed with { State = JobState.Lost }, Now).Title);
    }

    // MARK: Numbers

    [Theory]
    [InlineData(0, "0:00")]
    [InlineData(189, "3:09")]
    [InlineData(3852, "1:04:12")]
    [InlineData(-5, "0:00")]
    public void Clock(int seconds, string expected) => Assert.Equal(expected, Texts.Clock(TimeSpan.FromSeconds(seconds)));

    [Theory]
    [InlineData(45, "45 sec", "45 Sek.")]
    [InlineData(90, "2 min", "2 Min.")]
    [InlineData(1800, "30 min", "30 Min.")]
    [InlineData(7200, "2 hr", "2 Std.")]
    [InlineData(5400, "1 hr 30 min", "1 Std. 30 Min.")]
    public void Length(int seconds, string english, string german)
    {
        Assert.Equal(english, En.Length(TimeSpan.FromSeconds(seconds)));
        Assert.Equal(german, De.Length(TimeSpan.FromSeconds(seconds)));
    }

    [Theory]
    [InlineData(30, "just now", "gerade eben")]
    [InlineData(300, "5 min ago", "vor 5 Min.")]
    [InlineData(10_800, "3 hr ago", "vor 3 Std.")]
    [InlineData(108_000, "yesterday", "gestern")]
    [InlineData(345_600, "4 days ago", "vor 4 Tagen")]
    public void Ago(int seconds, string english, string german)
    {
        Assert.Equal(english, En.Ago(Now.AddSeconds(-seconds), Now));
        Assert.Equal(german, De.Ago(Now.AddSeconds(-seconds), Now));
    }

    [Theory]
    [InlineData(0, "0 B")]
    [InlineData(512, "512 B")]
    [InlineData(1536, "1.5 KB")]
    [InlineData(536870912, "512 MB")]
    [InlineData(21474836480, "20 GB")]
    public void Bytes(long count, string expected) => Assert.Equal(expected, En.Bytes(count));
}
