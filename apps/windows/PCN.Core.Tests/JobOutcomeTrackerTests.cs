using PCN.Core.Models;
using PCN.Core.State;

namespace PCN.Core.Tests;

public class JobOutcomeTrackerTests
{
    private static readonly DateTimeOffset Launch = Fixture.Now;

    private static Job Job(string id, JobState state, DateTimeOffset? finished = null) =>
        new() { Id = id, State = state, Finished = finished, Spec = new JobSpec { Name = id, Project = "web" } };

    [Theory]
    [InlineData(JobState.Succeeded)]
    [InlineData(JobState.Failed)]
    [InlineData(JobState.TimedOut)]
    [InlineData(JobState.Lost)]
    public void ReportsATransitionItSaw(JobState outcome)
    {
        var tracker = new JobOutcomeTracker(Launch);
        Assert.False(tracker.Observe(Job("j-1", JobState.Queued)));
        Assert.False(tracker.Observe(Job("j-1", JobState.Running)));
        Assert.True(tracker.Observe(Job("j-1", outcome, Launch.AddMinutes(1))));
    }

    [Fact]
    public void ReportsEachJobOnlyOnce()
    {
        var tracker = new JobOutcomeTracker(Launch);
        tracker.Observe(Job("j-1", JobState.Running));
        Assert.True(tracker.Observe(Job("j-1", JobState.Failed, Launch.AddMinutes(1))));
        Assert.False(tracker.Observe(Job("j-1", JobState.Failed, Launch.AddMinutes(1))));
        // A late, contradictory update does not count again either.
        Assert.False(tracker.Observe(Job("j-1", JobState.Succeeded, Launch.AddMinutes(2))));
    }

    [Fact]
    public void NeverReportsCancelledJobs()
    {
        var tracker = new JobOutcomeTracker(Launch);
        tracker.Observe(Job("j-1", JobState.Running));
        Assert.False(tracker.Observe(Job("j-1", JobState.Cancelled, Launch.AddMinutes(1))));
        Assert.False(tracker.Observe(Job("j-2", JobState.Cancelled, Launch.AddMinutes(1))));
    }

    [Fact]
    public void JobsFirstSeenFinished_CountOnlyIfTheyEndedAfterLaunch()
    {
        var tracker = new JobOutcomeTracker(Launch);
        Assert.False(tracker.Observe(Job("old", JobState.Succeeded, Launch.AddHours(-1))));
        Assert.False(tracker.Observe(Job("no-time", JobState.Failed)));
        Assert.True(tracker.Observe(Job("quick", JobState.Succeeded, Launch.AddSeconds(5))));
    }

    [Fact]
    public void PruneForgetsJobsNoLongerListed()
    {
        var tracker = new JobOutcomeTracker(Launch);
        tracker.Observe(Job("j-1", JobState.Running));
        tracker.Observe(Job("j-2", JobState.Running));
        tracker.Prune(new HashSet<string> { "j-2" });

        // j-1 is new again; it finished after launch, so it is reported (rather than lost).
        Assert.True(tracker.Observe(Job("j-1", JobState.Succeeded, Launch.AddMinutes(1))));
        Assert.True(tracker.Observe(Job("j-2", JobState.Succeeded, Launch.AddMinutes(1))));
    }
}
