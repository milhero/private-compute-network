using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using PCN.Core.Display;
using PCN.Core.Models;
using PCN.Core.State;

namespace PCN.Tray.Views;

/// <summary>Running and waiting jobs grouped by device, each with its forecasts, Log and Cancel.</summary>
internal sealed class JobsScreen : Screen
{
    private readonly StackPanel list = new() { Spacing = Ui.Gap };
    private readonly LogPane log;
    private readonly List<(TextBlock Clock, Job Job)> clocks = [];
    private readonly List<(JobDetailsView View, string Job)> details = [];
    private string shown = "";
    private EmptyState? empty;

    public JobsScreen(ViewContext ctx) : base(ctx, ctx.Texts[TextKeys.Jobs])
    {
        ColumnDefinitions.Add(new ColumnDefinition { Width = Parts.Star });
        ColumnDefinitions.Add(new ColumnDefinition { Width = Parts.Auto });
        log = new LogPane(ctx).At(1);
        Grid.SetRowSpan(log, 2);
        Children.Add(log);
        Body = list;
        Scroller.SizeChanged += (_, _) => Centre();
    }

    public void ShowLog(Job job) => log.Show(job);

    public override void Leave() => log.Hide();

    public override void Render(NetworkState state, DateTimeOffset now)
    {
        // Rebuild only when the jobs changed, so a click on a button is not lost under the pointer.
        var key = string.Join(",", state.Jobs.Select(j => j.Id + j.State + j.Device + j.Waiting + j.Estimates.Count))
            + "|" + string.Join(",", state.Devices.Select(d => d.Name + d.Color)) + "|" + state.Connection + state.HubReachable;
        empty?.Show(state, now);
        if (key == shown)
        {
            // What the jobs use comes with every sign of life of their devices.
            foreach (var (view, id) in details)
                if (state.JobById(id) is { } job) view.Show(job, state);
            return;
        }
        shown = key;
        list.Children.Clear();
        clocks.Clear();
        details.Clear();
        empty = null;
        var groups = JobsPage.Build(state.Jobs, state.Devices);
        if (groups.Count == 0)
        {
            empty = new EmptyState(Ctx);
            empty.Show(state, now);
            list.Children.Add(empty);
            Centre();
            return;
        }
        foreach (var group in groups) list.Children.Add(Group(group, now));
    }

    public override void Tick(DateTimeOffset now)
    {
        foreach (var (clock, job) in clocks)
            clock.Text = job.State == JobState.Queued ? T.QueuedJobWaitLabel(job, now) ?? "" : T.RunningJobClock(job, now);
    }

    /// <summary>In the middle of the page, a little above it, where the eye looks for the middle.</summary>
    private void Centre()
    {
        if (empty is not null) empty.MinHeight = Math.Max(0, Scroller.ActualHeight - Ui.PagePadding - 72);
    }

    private Border Group(JobGroup group, DateTimeOffset now)
    {
        var stack = new StackPanel();
        var header = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 8, Margin = new Thickness(0, 0, 0, 8) };
        if (group.Device is { } device)
        {
            header.Children.Add(Parts.Dot(P.Device(group.Color, device)));
            var name = Parts.Mono(device, 13, P.Text, FontWeights.SemiBold);
            name.MaxWidth = 420 * Ui.Scale;
            header.Children.Add(name);
        }
        else
        {
            header.Children.Add(Parts.Dot(P.Waiting));
            header.Children.Add(Parts.Text(T[TextKeys.WaitingForDevice], 13, FontWeights.SemiBold, P.Text));
        }
        header.Children.Add(Parts.Text(group.Jobs.Count.ToString(T.Culture), 12.5, brush: P.TertiaryText));
        stack.Children.Add(header);
        for (var i = 0; i < group.Jobs.Count; i++)
        {
            if (i > 0) stack.Children.Add(Parts.Hairline(P));
            stack.Children.Add(Row(group.Jobs[i], now));
        }
        return Parts.Card(P, stack, new Thickness(18, 14, 18, 8));
    }

    private Grid Row(Job job, DateTimeOffset now)
    {
        var row = Parts.Columns(Parts.Star, Parts.Auto, Parts.Auto);
        row.ColumnSpacing = 14;
        row.Padding = new Thickness(0, 8, 0, 8);

        var name = new NameLine(Parts.Mono(Texts.JobTitle(job), 13, P.Text, FontWeights.SemiBold),
            job.Spec.Project.Length > 0 ? Parts.Text(job.Spec.Project, 12.5, brush: P.SecondaryText) : null);
        var text = new StackPanel { Spacing = 2 };
        text.Children.Add(name);
        var detail = job.State == JobState.Queued
            ? T.WaitingReason(job) ?? T.StateName(job.State)
            : T.RunningJobDetail(job, now) ?? T.StateName(job.State);
        text.Children.Add(Parts.Text(detail, 12, brush: job.State == JobState.Queued ? P.Waiting : P.SecondaryText));
        if (T.JobEstimates(job) is { } estimates)
        {
            var line = Parts.Wrapping(estimates, 12, P.TertiaryText);
            ToolTipService.SetToolTip(line, T.JobEstimateReasons(job));
            text.Children.Add(line);
        }
        var more = new JobDetailsView(Ctx);
        more.Show(job, Ctx.Model.State);
        details.Add((more, job.Id));
        text.Children.Add(more);
        row.Children.Add(text);

        var clock = Parts.Text("", 12.5, brush: P.SecondaryText).At(1);
        clock.Text = job.State == JobState.Queued ? T.QueuedJobWaitLabel(job, now) ?? "" : T.RunningJobClock(job, now);
        clocks.Add((clock, job));
        row.Children.Add(clock);

        var showLog = Parts.Button(T[TextKeys.Log], P, glyph: Glyphs.Log, quiet: true);
        showLog.Click += (_, _) => log.Show(job);
        var cancel = Parts.Button(T[TextKeys.CancelJob], P, quiet: true);
        cancel.Click += (_, _) => Cancel(job);
        row.Children.Add(Parts.Stack(4, Orientation.Horizontal, showLog, cancel).At(2));
        return row;
    }
}
