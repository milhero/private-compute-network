using System.Text;
using Microsoft.Extensions.Time.Testing;
using PCN.Core.LocalApi;
using PCN.Core.Presence;

namespace PCN.Core.Tests;

public class PresenceTests
{
    private sealed class FixedSource(PresenceSample sample) : IPresenceSource
    {
        public PresenceSample Current { get; set; } = sample;
        public int Calls { get; private set; }

        public PresenceSample Sample()
        {
            Calls++;
            return Current;
        }
    }

    [Theory]
    [InlineData(UserNotificationState.RunningD3DFullScreen, true)]
    [InlineData(UserNotificationState.PresentationMode, true)]
    [InlineData(UserNotificationState.Busy, true)]
    [InlineData(UserNotificationState.AcceptsNotifications, false)]
    [InlineData(UserNotificationState.QuietTime, false)]
    [InlineData(UserNotificationState.NotPresent, false)]
    [InlineData(UserNotificationState.App, false)]
    public void Fullscreen_ForGamesPresentationsAndBusyFullScreenPrograms(UserNotificationState state, bool fullscreen) =>
        Assert.Equal(fullscreen, PresenceMath.IsFullscreen(state));

    [Fact]
    public void Idle_FromTickCounts()
    {
        Assert.Equal(TimeSpan.FromSeconds(90), PresenceMath.IdleFromTicks(1_090_000, 1_000_000));
        Assert.Equal(TimeSpan.Zero, PresenceMath.IdleFromTicks(500, 500));
    }

    [Fact]
    public void Idle_SurvivesTheTickWrapAfter49Days()
    {
        // The last input was 1000 ms before the counter wrapped, now is 5 ms after.
        Assert.Equal(TimeSpan.FromMilliseconds(1005), PresenceMath.IdleFromTicks(5, uint.MaxValue - 999));
    }

    [Fact]
    public void Idle_InputNewerThanTheClockReadingIsJustNow() =>
        Assert.Equal(TimeSpan.Zero, PresenceMath.IdleFromTicks(1_000, 1_016));

    [Theory]
    [InlineData(false, 0, """{"fullscreen":false,"idle":"0s"}""")]
    [InlineData(true, 90_700, """{"fullscreen":true,"idle":"1m30s"}""")]
    [InlineData(false, 7_384_000, """{"fullscreen":false,"idle":"2h3m4s"}""")]
    public void Report_JsonMatchesTheAgent(bool fullscreen, long idleMs, string json)
    {
        var report = PresenceReport.From(new PresenceSample(fullscreen, TimeSpan.FromMilliseconds(idleMs)));
        Assert.Equal(json, Encoding.UTF8.GetString(report.ToJsonUtf8()));
    }

    [Fact]
    public async Task Reporter_SendsOnlyWhileTheAgentIsReachable()
    {
        var backend = new FakeBackend();
        var source = new FixedSource(new PresenceSample(true, TimeSpan.FromSeconds(3)));
        var reachable = false;
        var reporter = new PresenceReporter(backend, source, () => reachable);
        var ct = TestContext.Current.CancellationToken;

        Assert.False(await reporter.ReportOnceAsync(ct));
        Assert.Empty(backend.PresenceCalls);
        Assert.Equal(0, source.Calls);

        reachable = true;
        Assert.True(await reporter.ReportOnceAsync(ct));
        Assert.Equal(new PresenceReport(true, TimeSpan.FromSeconds(3)), Assert.Single(backend.PresenceCalls));
    }

    [Fact]
    public async Task Reporter_ShrugsOffFailures()
    {
        var backend = new FakeBackend { Presence = _ => throw new BackendException(BackendErrorKind.AgentUnreachable, "gone") };
        var reporter = new PresenceReporter(backend, new FixedSource(default), () => true);
        Assert.False(await reporter.ReportOnceAsync(TestContext.Current.CancellationToken));

        var broken = new PresenceReporter(new FakeBackend(), new ThrowingSource(), () => true);
        Assert.False(await broken.ReportOnceAsync(TestContext.Current.CancellationToken));
    }

    [Fact]
    public async Task Reporter_RunsEveryTwentySeconds()
    {
        var time = new FakeTimeProvider(Fixture.Now);
        var backend = new FakeBackend();
        var reporter = new PresenceReporter(backend, new FixedSource(new PresenceSample(false, TimeSpan.FromMinutes(5))), () => true, time);
        using var stop = CancellationTokenSource.CreateLinkedTokenSource(TestContext.Current.CancellationToken);

        var run = reporter.RunAsync(stop.Token);
        await Wait.Until(() => backend.PresenceCalls.Count == 1);

        time.Advance(TimeSpan.FromSeconds(19));
        await Task.Delay(50, TestContext.Current.CancellationToken);
        Assert.Single(backend.PresenceCalls);

        time.Advance(TimeSpan.FromSeconds(1));
        await Wait.Until(() => backend.PresenceCalls.Count == 2);

        await stop.CancelAsync();
        await run;
    }

    private sealed class ThrowingSource : IPresenceSource
    {
        public PresenceSample Sample() => throw new InvalidOperationException("No session.");
    }

    [Fact]
    public void HostCpuComesFromTwoSamples()
    {
        // Kernel time includes idle time, as GetSystemTimes reports it.
        var first = new CpuTimes(Idle: 1_000, Kernel: 1_500, User: 500);
        var second = new CpuTimes(Idle: 1_300, Kernel: 2_100, User: 900);
        Assert.Equal(70.0, PresenceMath.CpuPercent(first, second)!.Value, 3);
        Assert.Null(PresenceMath.CpuPercent(null, second));
        Assert.Null(PresenceMath.CpuPercent(second, second));
        Assert.Equal(0.0, PresenceMath.CpuPercent(first, first with { Idle = 2_000, Kernel = 2_500 }));
    }

    [Fact]
    public async Task FirstReportSendsNoHostCpu()
    {
        var backend = new FakeBackend();
        var source = new SequenceSource(
            new PresenceSample(false, TimeSpan.Zero, new CpuTimes(1_000, 1_500, 500)),
            new PresenceSample(false, TimeSpan.Zero, new CpuTimes(1_300, 2_100, 900)));
        var reporter = new PresenceReporter(backend, source, () => true);
        await reporter.ReportOnceAsync(TestContext.Current.CancellationToken);
        await reporter.ReportOnceAsync(TestContext.Current.CancellationToken);
        Assert.Null(backend.PresenceCalls[0].HostCpuPercent);
        Assert.Equal(70.0, backend.PresenceCalls[1].HostCpuPercent!.Value, 3);
        Assert.Equal("""{"fullscreen":false,"idle":"0s","host_cpu_percent":70}""", Encoding.UTF8.GetString(backend.PresenceCalls[1].ToJsonUtf8()));
        Assert.DoesNotContain("host_cpu", Encoding.UTF8.GetString(backend.PresenceCalls[0].ToJsonUtf8()));
    }

    [Fact]
    public void ReportCarriesThePcsMemory()
    {
        var report = PresenceReport.From(new PresenceSample(false, TimeSpan.Zero, Memory: new HostMemory(16, 32)));
        Assert.Equal("""{"fullscreen":false,"idle":"0s","host_mem_free":16,"host_mem_total":32}""", Encoding.UTF8.GetString(report.ToJsonUtf8()));
    }

    private sealed class SequenceSource(params PresenceSample[] samples) : IPresenceSource
    {
        private int next;
        public PresenceSample Sample() => samples[Math.Min(next++, samples.Length - 1)];
    }
}
