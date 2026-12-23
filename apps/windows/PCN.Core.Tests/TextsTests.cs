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
            // Every numbered string must survive formatting with enough arguments; reason texts
            // use named placeholders and are filled by Texts.Reason.
            if (key.StartsWith("Code_", StringComparison.Ordinal)) continue;
            _ = string.Format(CultureInfo.InvariantCulture, english, "a", "b", "c", "d");
            _ = string.Format(CultureInfo.InvariantCulture, de[key], "a", "b", "c", "d");
        }
    }

    private static HashSet<string> Placeholders(string text) => Placeholder().Matches(text).Select(m => m.Value).ToHashSet();

    [GeneratedRegex(@"\{\w+\}")]
    private static partial Regex Placeholder();

    // MARK: Header

    [Theory]
    [InlineData(ConnectionState.Starting, "Connecting…", "Looking for the local agent.")]
    [InlineData(ConnectionState.NotConfigured, "Not set up", "This PC has not joined a network yet. Add it with pcn setup.")]
    [InlineData(ConnectionState.AgentUnreachable, "Agent not running", "It may still be starting. This window updates by itself.")]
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
        Assert.Equal("Nicht eingerichtet", De.HeaderTitle(state));
        Assert.EndsWith("Mit pcn setup hinzufügen.", De.HeaderSubtitle(state));
        Assert.DoesNotContain("pcn setup", De.HeaderSubtitle(state with { Setup = SetupState.Ready }));
        Assert.Equal("Verschickt nur Jobs", De.HeaderTitle(state with { Setup = SetupState.SendsOnly }));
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

        Assert.Equal("CPU 88%", En.LoadLabel(Fixture.Device("desktop-pc").Load));
        Assert.Equal("CPU 88 %", De.LoadLabel(Fixture.Device("desktop-pc").Load));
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
        Assert.Equal("about 30 sec left", En.RunningJobDetail(job, Now.AddSeconds(204)));

        // From the forecast on, it says so instead of guessing.
        Assert.Equal("longer than expected", En.RunningJobDetail(job, Now.AddSeconds(234)));
        Assert.Equal("longer than expected", En.RunningJobDetail(job, Now.AddMinutes(10)));
        Assert.Equal("länger als erwartet", De.RunningJobDetail(job, Now.AddMinutes(10)));

        // Without a forecast, the limit.
        Assert.Equal("limit 30 min", En.RunningJobDetail(job with { Forecast = null }, Now));
        Assert.Equal("Limit 30 Min.", De.RunningJobDetail(job with { Forecast = null }, Now));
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

    // MARK: Estimates

    private static readonly DeviceEstimate Pc = new()
    {
        Device = "pc", Eligible = true, Busy = true, Wait = TimeSpan.FromMinutes(9), Finish = TimeSpan.FromMinutes(18),
    };
    private static readonly DeviceEstimate Mac = new()
    {
        Device = "mac", Eligible = true, Wake = TimeSpan.FromMinutes(1), Finish = TimeSpan.FromMinutes(25),
    };
    private static readonly DeviceEstimate Vps = new() { Device = "vps", Reason = "too few CPUs" };

    private static Job Open(JobState state, string? device, params DeviceEstimate[] estimates) =>
        new() { Id = "j-1", State = state, Device = device, Estimates = estimates };

    [Fact]
    public void Estimates_QueuedListsEveryDeviceBestFirst()
    {
        var job = Open(JobState.Queued, null, Pc, Mac, Vps);
        Assert.Equal("pc 18 min (waits 9 min) · mac 25 min (wakes up) · not on vps", En.JobEstimates(job));
        Assert.Equal("pc 18 Min. (wartet 9 Min.) · mac 25 Min. (wird geweckt) · nicht auf vps", De.JobEstimates(job));

        var fixture = Fixture.Job("j-queued0001");
        Assert.Equal("desktop-pc 18 min (waits 9 min) · workstation 1 hr 20 min (wakes up) · not on macbook-pro, vps",
            En.JobEstimates(fixture));
        Assert.Equal("desktop-pc 18 Min. (wartet 9 Min.) · workstation 1 Std. 20 Min. (wird geweckt) · nicht auf macbook-pro, vps",
            De.JobEstimates(fixture));
    }

    [Fact]
    public void Estimates_RunningListsOnlyTheOtherDevices()
    {
        var job = Open(JobState.Running, "pc", Pc, Mac with { Wake = null, Finish = TimeSpan.FromMinutes(14) }, Vps);
        Assert.Equal("elsewhere: mac 14 min · not on vps", En.JobEstimates(job));
        Assert.Equal("anderswo: mac 14 Min. · nicht auf vps", De.JobEstimates(job));

        // Rounded up: 13m20s is 14 min, a wait of 3m51s is 4.
        Assert.Equal("elsewhere: macbook-pro 14 min · desktop-pc 15 min (waits 4 min) · not on vps",
            En.JobEstimates(Fixture.Job("j-shard00002")));
        Assert.Equal("anderswo: macbook-pro 14 Min. · nicht auf vps", De.JobEstimates(Fixture.Job("j-abcdefghij")));

        // Nothing but its own device: no line.
        Assert.Null(En.JobEstimates(Open(JobState.Running, "pc", Pc)));
    }

    [Fact]
    public void Estimates_BusyWakeAndIneligible()
    {
        // A sleeping device says so even when it is also busy.
        Assert.Equal("mac 25 min (wakes up)", En.JobEstimates(Open(JobState.Queued, null, Mac with { Busy = true, Wait = TimeSpan.FromMinutes(5) })));
        // Busy without a wait, or without a finish time.
        Assert.Equal("pc 18 min", En.JobEstimates(Open(JobState.Queued, null, Pc with { Wait = null })));
        Assert.Equal("pc (waits 1 min)", En.JobEstimates(Open(JobState.Queued, null, Pc with { Wait = TimeSpan.FromSeconds(5), Finish = null })));
        // Only devices that cannot take it, listed once.
        Assert.Equal("not on mac, vps", En.JobEstimates(Open(JobState.Queued, null, new DeviceEstimate { Device = "mac" }, Vps)));
        Assert.Equal("nicht auf mac, vps", De.JobEstimates(Open(JobState.Queued, null, new DeviceEstimate { Device = "mac" }, Vps)));
    }

    [Fact]
    public void Estimates_NothingToSay()
    {
        Assert.Null(En.JobEstimates(Open(JobState.Queued, null)));
        Assert.Null(De.JobEstimates(Open(JobState.Running, "pc")));
        Assert.Null(En.JobEstimates(Open(JobState.Succeeded, "pc", Pc, Mac, Vps)));
        Assert.Null(En.JobEstimates(Fixture.Job("j-zyxwvutsrq")));
        Assert.Null(En.JobEstimateReasons(Open(JobState.Queued, null, Pc, Mac)));
        Assert.Null(En.JobEstimateReasons(Open(JobState.Queued, null, new DeviceEstimate { Device = "vps" })));
    }

    [Fact]
    public void Estimates_ReasonsForTheToolTip()
    {
        Assert.Equal("macbook-pro: No GPU\nvps: Too few CPUs", En.JobEstimateReasons(Fixture.Job("j-queued0001")));
        // Reasons the app knows are translated; the job's own device is left out.
        var job = Open(JobState.Running, "pc", Pc with { Eligible = false, Reason = "offline" }, Vps with { Reason = "gaming" });
        Assert.Equal("vps: Gaming", En.JobEstimateReasons(job));
        Assert.Equal("vps: Spiel läuft", De.JobEstimateReasons(job));
    }

    [Theory]
    [InlineData(0, "1 min", "1 Min.")]
    [InlineData(30, "1 min", "1 Min.")]
    [InlineData(540, "9 min", "9 Min.")]
    [InlineData(541, "10 min", "10 Min.")]
    [InlineData(3541, "1 hr", "1 Std.")]
    [InlineData(3600, "1 hr", "1 Std.")]
    [InlineData(4800, "1 hr 20 min", "1 Std. 20 Min.")]
    public void MinutesUp(int seconds, string english, string german)
    {
        Assert.Equal(english, En.MinutesUp(TimeSpan.FromSeconds(seconds)));
        Assert.Equal(german, De.MinutesUp(TimeSpan.FromSeconds(seconds)));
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
        var reused = done with { Device = null, Reused = "j-abcdefghij" };
        Assert.Equal(("build finished", "web · Reused"), En.Notification(reused, Now));
        Assert.Equal("Übernommen", De.Place(reused));
        Assert.Equal("vps", De.Place(done));
        Assert.Null(HistoryPage.Rows([reused], Now)[0].Duration);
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
