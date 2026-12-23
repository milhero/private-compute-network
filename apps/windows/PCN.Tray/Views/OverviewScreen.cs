using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using PCN.Core.Display;
using PCN.Core.Models;
using PCN.Core.State;

namespace PCN.Tray.Views;

/// <summary>
/// The overview: figures for today, the week or the month, what runs now and what comes next,
/// compute time per device, today's activity and the last finished jobs.
/// </summary>
internal sealed class OverviewScreen : Screen
{
    private readonly Segmented period;
    private readonly Grid figures = new() { ColumnSpacing = Ui.Gap, RowSpacing = Ui.Gap };
    private List<FrameworkElement> figureCards = [];
    private int figureColumns;
    private readonly StackPanel running = new() { Spacing = 10 };
    private readonly StackPanel chart = new() { Spacing = 14 };
    private readonly StackPanel timeline = new() { Spacing = 14 };
    private readonly StackPanel recent = new() { Spacing = 2 };
    private (Stats Current, Stats Previous)? stats;
    private IReadOnlyList<Job> loaded = [];
    private string? failure;
    private int ticks;
    private DateTime loadedDay;
    private string shown = "";
    private string runningShown = "";
    private readonly List<Action<OverviewModel, DateTimeOffset>> live = [];

    public OverviewScreen(ViewContext ctx) : base(ctx, ctx.Texts[TextKeys.NavOverview])
    {
        period = new Segmented(P, T[TextKeys.NavOverview], T[TextKeys.PeriodToday], T[TextKeys.PeriodWeek], T[TextKeys.PeriodMonth]);
        period.SelectionChanged += (_, _) => Reload();
        AddToHeader(period);

        var middle = Parts.Columns(Parts.Stars(1.1), Parts.Star);
        middle.ColumnSpacing = Ui.Gap;
        middle.Children.Add(Parts.Card(P, running).At(0));
        middle.Children.Add(Parts.Card(P, chart).At(1));

        var bottom = Parts.Columns(Parts.Stars(2), Parts.Star);
        bottom.ColumnSpacing = Ui.Gap;
        bottom.Children.Add(Parts.Card(P, timeline).At(0));
        bottom.Children.Add(Parts.Card(P, recent).At(1));

        Scroller.Content = Parts.Stack(Ui.Gap, Orientation.Vertical, figures, middle, bottom);
        figures.SizeChanged += (_, e) => ArrangeFigures(e.NewSize.Width);
    }

    private Period Period => (Period)period.Selected;

    public override void Reload()
    {
        var now = DateTimeOffset.Now;
        var day = PeriodRange.For(Period.Today, now, Ctx.Data.Zone);
        loadedDay = TimeZoneInfo.ConvertTime(now, Ctx.Data.Zone).Date;
        Load(async () =>
            {
                var s = await Ctx.Data.StatsAsync(Period, now);
                // From a day earlier: a job started before midnight that ran into today is on today's timeline too.
                var today = await Ctx.Data.JobsAsync(new JobQuery { Since = day.From.AddDays(-1), Limit = 1000 });
                var latest = await Ctx.Data.JobsAsync(new JobQuery { Limit = 20 });
                return (s, today.Concat(latest).ToList());
            },
            result =>
            {
                failure = null;
                stats = result.s;
                loaded = result.Item2;
                Render(Ctx.Model.State, DateTimeOffset.Now);
            },
            message =>
            {
                failure = message;
                Render(Ctx.Model.State, DateTimeOffset.Now);
            },
            kind: "overview");
    }

    /// <summary>The live jobs win over the loaded ones: they are newer.</summary>
    private List<Job> Jobs(NetworkState state)
    {
        var byId = new Dictionary<string, Job>();
        foreach (var job in loaded) byId[job.Id] = job;
        foreach (var job in state.Jobs) byId[job.Id] = job;
        return byId.Values.ToList();
    }

    public override void Render(NetworkState state, DateTimeOffset now)
    {
        // Redraw only when something shown changed; the clocks move in Tick. Rebuilding under the
        // pointer would swallow clicks.
        var key = string.Join(",", state.Jobs.Select(j => $"{j.Id}{j.State}{j.Device}{j.Started}{j.Finished}{j.Estimates.Count}{j.Waiting}"))
            + "|" + string.Join(",", state.Devices.Select(d => d.Name + d.Color))
            + "|" + failure + "|" + System.Runtime.CompilerServices.RuntimeHelpers.GetHashCode(loaded)
            + "|" + (stats is null ? 0 : System.Runtime.CompilerServices.RuntimeHelpers.GetHashCode(stats.Value.Current));
        if (key == shown) return;
        shown = key;
        var jobs = Jobs(state);
        var model = Overview.Build(stats?.Current ?? new Stats(), stats?.Previous ?? new Stats(), jobs, state.Devices, now);
        RenderFigures(model);
        RenderRunning(model, now);
        RenderChart(model);
        RenderTimeline(jobs, state, now);
        RenderRecent(model, now);
    }

    public override void Tick(DateTimeOffset now)
    {
        // After midnight "today" is a new day: load its figures.
        if (TimeZoneInfo.ConvertTime(now, Ctx.Data.Zone).Date != loadedDay)
        {
            Reload();
            return;
        }
        var state = Ctx.Model.State;
        var model = Overview.Build(stats?.Current ?? new Stats(), stats?.Previous ?? new Stats(), Jobs(state), state.Devices, now);
        RenderRunning(model, now);
        // The running bar and the line for now move slowly; redraw them twice a minute.
        if (++ticks % 30 == 0) RenderTimeline(Jobs(state), state, now);
    }

    private void RenderFigures(OverviewModel model)
    {
        figures.Children.Clear();
        figures.ColumnDefinitions.Clear();
        figures.RowDefinitions.Clear();
        figureCards = [];
        if (failure is { } message)
        {
            figures.Children.Add(Failure(message));
            return;
        }
        var cards = new List<FrameworkElement>();
        var jobsTitle = Period switch { Period.Today => TextKeys.KpiJobsToday, Period.Week => TextKeys.KpiJobsWeek, _ => TextKeys.KpiJobsMonth };
        cards.Add(Figure(T[jobsTitle], model.Jobs.Count.ToString(T.Culture), T.Delta(model.Jobs.Delta, Period)));
        var idle = T[model.Jobs.Count > 0 ? TextKeys.KpiNoneFinished : TextKeys.KpiNoJobs];
        cards.Add(model.Compute.Total > TimeSpan.Zero
            ? Figure(T[TextKeys.KpiComputed], T.Length(model.Compute.Total),
                string.Join(" · ", model.Compute.PerDevice.Select(d => d.Device + " " + T.Length(d.Time))))
            : Figure(T[TextKeys.KpiComputed], "–", idle));
        var success = model.Success;
        cards.Add(Figure(T[TextKeys.KpiSucceeded],
            success.Counted == 0 ? "–" : string.Format(T.Culture, T[TextKeys.KpiSucceededOf], success.Succeeded, success.Counted),
            success.Counted == 0 ? idle
                : success.Failed == 0 ? T[TextKeys.KpiNoneFailed]
                : string.Format(T.Culture, T[TextKeys.KpiFailed], success.Failed),
            success.Failed > 0 ? P.Failure : null));
        if (model.Saved is { } saved)
            cards.Add(Figure(T[TextKeys.KpiFaster], T.Length(saved.Time), T[TextKeys.KpiFasterDetail]));
        figureCards = cards;
        figureColumns = 0;
        ArrangeFigures(figures.ActualWidth);
    }

    /// <summary>The figures side by side; in two rows when the window is too narrow for their values.</summary>
    private void ArrangeFigures(double width)
    {
        if (figureCards.Count == 0) return;
        var columns = width > 0 && (width - (figureCards.Count - 1) * Ui.Gap) / figureCards.Count < 200 * Ui.Scale
            ? (figureCards.Count + 1) / 2
            : figureCards.Count;
        if (columns == figureColumns) return;
        figureColumns = columns;
        figures.Children.Clear();
        figures.ColumnDefinitions.Clear();
        figures.RowDefinitions.Clear();
        for (var c = 0; c < columns; c++) figures.ColumnDefinitions.Add(new ColumnDefinition { Width = Parts.Star });
        for (var r = 0; r < (figureCards.Count + columns - 1) / columns; r++) figures.RowDefinitions.Add(new RowDefinition { Height = Parts.Auto });
        for (var i = 0; i < figureCards.Count; i++) figures.Children.Add(figureCards[i].At(i % columns, i / columns));
    }

    private Border Figure(string title, string value, string detail, Microsoft.UI.Xaml.Media.Brush? detailBrush = null)
    {
        var stack = Parts.Stack(4, Orientation.Vertical,
            Parts.Text(title, 13, brush: P.SecondaryText),
            Parts.Text(value, 26, FontWeights.SemiBold, P.Text),
            Parts.Text(detail, 12.5, brush: detailBrush ?? P.TertiaryText));
        return Parts.Card(P, stack);
    }

    private void RenderRunning(OverviewModel model, DateTimeOffset now)
    {
        var state = Ctx.Model.State;
        // "Nothing running" only when the hub could say so; otherwise why nothing is known.
        var known = state.Connection == ConnectionState.Connected && state.HubReachable;
        // Only another set of jobs builds the card again. Everything that moves in it, the bar above
        // all, is kept and updated, so loading fresh figures does not make it start over.
        var key = string.Join(",", model.Running.Select(r => r.Job.Id + r.Job.State + r.Job.Device + r.Color)) + "|" +
            string.Join(",", model.Next.Select(j => j.Id + j.Waiting)) + "|" + model.Waiting + "|" + known + state.Connection + state.Setup;
        if (key == runningShown)
        {
            foreach (var update in live) update(model, now);
            return;
        }
        runningShown = key;
        live.Clear();
        running.Children.Clear();
        if (model.Running.Count == 0)
        {
            if (!known && model.Next.Count == 0)
            {
                running.Children.Add(Parts.Text(T.HeaderTitle(state), 15, FontWeights.SemiBold, P.Text));
                running.Children.Add(Parts.Wrapping(T.HeaderSubtitle(state), 12.5, P.TertiaryText));
                if (state.OffersSetup)
                {
                    var setUp = Parts.Button(T[TextKeys.SetUp], P, accent: true);
                    setUp.HorizontalAlignment = HorizontalAlignment.Left;
                    setUp.Click += (_, _) => Ctx.Actions.SetUp();
                    running.Children.Add(setUp);
                }
                return;
            }
            running.Children.Add(Parts.Text(T[TextKeys.RunningNothing], 15, FontWeights.SemiBold, P.Text));
            if (model.Next.Count == 0)
            {
                running.Children.Add(Parts.Text(T[TextKeys.QueueEmpty], 12.5, brush: P.TertiaryText));
                return;
            }
        }
        else
        {
            running.Children.Add(Parts.Text(T[TextKeys.RunningNow], 13, FontWeights.Medium, P.SecondaryText));
            var first = model.Running[0];
            running.Children.Add(RunningJob(first, now));
            foreach (var other in model.Running.Skip(1).Take(3))
            {
                var job = other.Job;
                running.Children.Add(CompactRow(job, P.Device(other.Color, job.Device ?? ""), job.Device ?? "", T.RunningJobClock(job, now), out var note));
                live.Add((m, t) => note.Text = T.RunningJobClock(m.Running.FirstOrDefault(x => x.Job.Id == job.Id)?.Job ?? job, t));
            }
            if (model.Running.Count > 4) running.Children.Add(Parts.Text(T.MoreRows(model.Running.Count - 4), 12, brush: P.TertiaryText));
        }
        if (model.Next.Count > 0)
        {
            var label = Parts.Caption(T[TextKeys.Next], P);
            label.Margin = new Thickness(0, 8, 0, 0);
            running.Children.Add(label);
            foreach (var job in model.Next)
            {
                running.Children.Add(CompactRow(job, P.Waiting, job.Spec.Project, T.WaitingReason(job) ?? T.QueuedJobWaitLabel(job, now) ?? "", out var note));
                live.Add((_, t) => note.Text = T.WaitingReason(job) ?? T.QueuedJobWaitLabel(job, t) ?? "");
            }
            if (model.Waiting > model.Next.Count)
                running.Children.Add(Parts.Text(T.MoreRows(model.Waiting - model.Next.Count), 12, brush: P.TertiaryText));
        }
    }

    private StackPanel RunningJob(RunningJob r, DateTimeOffset now)
    {
        var job = r.Job;
        var device = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 7 };
        device.Children.Add(Parts.Dot(P.Device(r.Color, job.Device ?? "")));
        device.Children.Add(Parts.Mono(job.Device ?? "", 12.5, P.SecondaryText));

        var name = new NameLine(Parts.Mono(Texts.JobTitle(job), 16, P.Text, FontWeights.SemiBold),
            job.Spec.Project.Length > 0 ? Parts.Text(string.Format(T.Culture, T[TextKeys.ForProject], job.Spec.Project), 13, brush: P.SecondaryText) : null);

        var progress = Parts.Columns(Parts.Star, Parts.Auto);
        progress.ColumnSpacing = 12;
        var bar = new JobProgress(P);
        progress.Children.Add(bar);
        var share = Parts.Text("", 12.5, brush: P.SecondaryText).At(1);
        progress.Children.Add(share);
        var detail = Parts.Text("", 12.5, brush: P.TertiaryText);
        var more = new JobDetailsView(Ctx);
        void Show(RunningJob current, DateTimeOffset t)
        {
            bar.Show(current.Progress);
            share.Text = current.Progress is { } p ? T.Percent(p * 100) : T.RunningJobClock(current.Job, t);
            detail.Text = T.RunningJobDetail(current.Job, t) ?? T.RunningJobClock(current.Job, t);
            detail.Foreground = current.Overrun ? P.Waiting : P.TertiaryText;
            more.Show(current.Job, Ctx.Model.State);
        }
        Show(r, now);
        live.Add((m, t) =>
        {
            if (m.Running.FirstOrDefault(x => x.Job.Id == job.Id) is { } current) Show(current, t);
        });

        var log = Parts.Button(T[TextKeys.LiveLog], P, glyph: Glyphs.Log);
        log.Click += (_, _) => Ctx.Actions.ShowLog(job);
        var cancel = Parts.Button(T[TextKeys.CancelJob], P, quiet: true);
        cancel.Click += (_, _) => Cancel(job);
        var buttons = Parts.Stack(8, Orientation.Horizontal, log, cancel);
        buttons.Margin = new Thickness(0, 4, 0, 0);

        return Parts.Stack(8, Orientation.Vertical, device, name, progress, detail, more, buttons);
    }

    /// <summary>A job in one line: dot, name, detail, and on the right a short note.</summary>
    private Button CompactRow(Job job, Microsoft.UI.Xaml.Media.Brush dot, string detail, string trailing) =>
        CompactRow(job, dot, detail, trailing, out _);

    private Button CompactRow(Job job, Microsoft.UI.Xaml.Media.Brush dot, string detail, string trailing, out TextBlock note)
    {
        var row = Parts.Columns(Parts.Auto, Parts.Star, Parts.Auto);
        row.ColumnSpacing = 10;
        row.Children.Add(Parts.Dot(dot).At(0));
        row.Children.Add(new NameLine(Parts.Mono(Texts.JobTitle(job), 12.5, P.Text),
            detail.Length > 0 ? Parts.Text(detail, 12.5, brush: P.SecondaryText) : null, 10).At(1));
        note = Parts.Text(trailing, 12, brush: P.TertiaryText).At(2);
        note.MaxWidth = 220;
        ToolTipService.SetToolTip(note, trailing.Length > 0 ? trailing : null);
        row.Children.Add(note);
        var button = Parts.RowButton(row, Texts.JobName(job), P, new Thickness(6, 5, 6, 5));
        button.Margin = new Thickness(-6, 0, -6, 0);
        button.Click += (_, _) => Ctx.Actions.ShowLog(job);
        return button;
    }

    private void RenderChart(OverviewModel model)
    {
        chart.Children.Clear();
        var title = Period switch { Period.Today => TextKeys.ChartToday, Period.Week => TextKeys.ChartWeek, _ => TextKeys.ChartMonth };
        var header = Parts.Columns(Parts.Star, Parts.Auto);
        header.Children.Add(Parts.Text(T[title], 13, FontWeights.Medium, P.SecondaryText));
        chart.Children.Add(header);
        if (failure is { } message)
        {
            // Not "no jobs": the figures could not be loaded. The retry sits with the figures above.
            var note = Parts.Wrapping(string.Format(T.Culture, T[TextKeys.LoadFailed], message), 12.5, P.TertiaryText);
            note.Margin = new Thickness(0, 12, 0, 0);
            chart.Children.Add(note);
            return;
        }
        header.Children.Add(StackedBars.Legend(model.Chart, P).At(1));
        chart.Children.Add(new StackedBars(model.Chart, P, T, month: Period == Period.Month));
    }

    private void RenderTimeline(IReadOnlyList<Job> jobs, NetworkState state, DateTimeOffset now)
    {
        timeline.Children.Clear();
        var header = Parts.Columns(Parts.Star, Parts.Auto);
        header.Children.Add(Parts.Text(T[TextKeys.TimelineToday], 13, FontWeights.Medium, P.SecondaryText));
        header.Children.Add(Parts.Text(T[TextKeys.TimelineHint], 12, brush: P.TertiaryText).At(1));
        timeline.Children.Add(header);
        var day = PeriodRange.For(Period.Today, now, Ctx.Data.Zone);
        var model = Timeline.Build(jobs, state.Devices, day.From, day.To, now, Ctx.Data.Zone);
        if (model.Rows.Count == 0)
        {
            // Without devices (the agent is not running or nothing is set up) an empty frame says nothing.
            var none = Parts.Wrapping(state.Connection == ConnectionState.Connected ? T[TextKeys.NoDevices] : T.HeaderTitle(state), 12.5, P.TertiaryText);
            none.Margin = new Thickness(0, 12, 0, 0);
            timeline.Children.Add(none);
            return;
        }
        timeline.Children.Add(new TimelineChart(model, P, T, Ctx.Actions.ShowLog));
    }

    private void RenderRecent(OverviewModel model, DateTimeOffset now)
    {
        recent.Children.Clear();
        var title = Parts.Text(T[TextKeys.Recent], 13, FontWeights.Medium, P.SecondaryText);
        title.Margin = new Thickness(0, 0, 0, 10);
        recent.Children.Add(title);
        if (model.Recent.Count == 0)
        {
            // Without the loaded list, "no finished jobs" would not be true.
            recent.Children.Add(failure is { } message
                ? Parts.Wrapping(string.Format(T.Culture, T[TextKeys.LoadFailed], message), 12.5, P.TertiaryText)
                : Parts.Text(T[TextKeys.RecentNone], 12.5, brush: P.TertiaryText));
            return;
        }
        foreach (var job in model.Recent)
        {
            var dot = P.For(job.State);
            var row = CompactRow(job, dot, job.Spec.Project, job.Finished is { } at ? T.FinishedAt(at, now) : "");
            ToolTipService.SetToolTip(row, T.StateName(job.State));
            recent.Children.Add(row);
        }
    }
}
