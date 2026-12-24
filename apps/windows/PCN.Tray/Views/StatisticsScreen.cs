using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using PCN.Core.Display;
using PCN.Core.Models;
using PCN.Core.State;
using PCN.Tray.Services;

namespace PCN.Tray.Views;

/// <summary>
/// What the network did today, in the last days or ever: the figures, the compute time over time and
/// by device, and each project with how often it succeeds and where it runs fastest.
/// </summary>
internal sealed class StatisticsScreen : Screen
{
    private const int MostRows = 8;
    private const double NarrowWidth = 820;

    /// <summary>The open projects stay open when the page draws again.</summary>
    private static readonly HashSet<string> Opened = [];

    private readonly Segmented span;
    private readonly FigureRow figures;
    private readonly StackPanel chart = new() { Margin = new Thickness(0, 14, 0, 0) };
    private readonly TextBlock chartTitle, busiest;
    private readonly StackPanel devices = new() { Margin = new Thickness(0, 6, 0, 0) };
    private readonly StackPanel projects = new();
    private readonly StackPanel page;

    /// <summary>An answer with the span it is for: while the next one loads, the page keeps showing this one.</summary>
    private (StatisticsSpan Span, Stats Stats, IReadOnlyList<Job> Jobs)? loaded;
    private DateTime loadedDay;
    private string shown = "";
    private bool narrow;

    public StatisticsScreen(ViewContext ctx) : base(ctx, ctx.Texts[TextKeys.NavStatistics])
    {
        span = new Segmented(P, T[TextKeys.NavStatistics], Enum.GetValues<StatisticsSpan>().Select(T.SpanName).ToArray());
        span.Select((int)StatisticsSpan.SevenDays, raise: false);
        span.SelectionChanged += (_, _) => Reload();
        AddToHeader(span);
        figures = new FigureRow(P);
        busiest = Parts.Text("", 13, brush: P.SecondaryText);
        var time = Parts.Section("", P, chart, busiest);
        chartTitle = (TextBlock)((Grid)time.Children[0]).Children[0];
        page = Parts.Stack(28, Orientation.Vertical, figures, time,
            Parts.Section(T[TextKeys.StatsDeviceTime], P, devices),
            Parts.Section(T[TextKeys.DeviceProjects], P, projects));
        Scroller.SizeChanged += (_, e) =>
        {
            if (narrow == e.NewSize.Width < NarrowWidth) return;
            narrow = !narrow;
            if (loaded is { } answer) RenderProjects(answer.Jobs, answer.Span);
        };
    }

    public override void Reload()
    {
        var now = DateTimeOffset.Now;
        var wanted = (StatisticsSpan)span.Selected;
        loadedDay = Today(now);
        Load(async () =>
            {
                var stats = Ctx.Data.StatisticsAsync(wanted, now);
                var jobs = Ctx.Data.AllJobsSinceAsync(HistoryFilter.Since(wanted, now, Ctx.Data.Zone));
                return (Stats: await stats, Jobs: await jobs);
            },
            answer =>
            {
                loaded = (wanted, answer.Stats, answer.Jobs);
                shown = "";
                Render(Ctx.Model.State, DateTimeOffset.Now);
            },
            message =>
            {
                loaded = null;
                shown = "";
                Body = Failure(message);
            },
            kind: "statistics");
    }

    private DateTime Today(DateTimeOffset now) => TimeZoneInfo.ConvertTime(now, Ctx.Data.Zone).Date;

    /// <summary>After midnight the day is new.</summary>
    public override void Tick(DateTimeOffset now)
    {
        if (Today(now) != loadedDay) Reload();
    }

    public override void Render(NetworkState state, DateTimeOffset now)
    {
        if (loaded is not { } answer) return;
        // Of the live state only the devices' names show here.
        var key = string.Join(",", state.Devices.Select(d => d.Name + d.RunsJobs));
        if (key == shown) return;
        shown = key;
        var model = Statistics.Build(answer.Span, answer.Stats, state.Devices, now, Ctx.Data.Zone);
        figures.Show(Figures(model));
        chartTitle.Text = T.StatisticsTitle(model);
        busiest.Text = T.Busiest(model) ?? "";
        chart.Children.Clear();
        chart.Children.Add(new ComputeBars(model.Chart, P, T, model.Unit));
        RenderDevices(model);
        RenderProjects(answer.Jobs, answer.Span);
        if (!ReferenceEquals(Body, page)) Body = page;
    }

    private IEnumerable<Figure> Figures(StatisticsModel model)
    {
        var none = T[TextKeys.KpiNoJobs];
        yield return new Figure(T[TextKeys.Jobs], model.Jobs.ToString("N0", T.Culture), T.JobsDetail(model));
        yield return new Figure(T[TextKeys.KpiComputed], model.Compute > TimeSpan.Zero ? T.Length(model.Compute) : "–",
            model.Jobs > 0 ? string.Format(T.Culture, T[TextKeys.StatsPerJob], T.Length(model.Compute / model.Jobs)) : none);
        var success = model.Success;
        yield return success.Counted == 0
            ? new Figure(T[TextKeys.KpiSucceeded], "–", none)
            : new Figure(T[TextKeys.KpiSucceeded], T.Percent((double)success.Succeeded / success.Counted * 100),
                success.Failed == 0 ? T[TextKeys.KpiNoneFailed] : string.Format(T.Culture, T[TextKeys.KpiFailed], success.Failed));
        if (model.Saved is { } saved)
            yield return new Figure(T[TextKeys.KpiFaster], T.Length(saved.Time), T[TextKeys.KpiFasterDetail]);
    }

    // MARK: Devices

    /// <summary>One line per device: its share as a bar, and how many jobs and how long.</summary>
    private void RenderDevices(StatisticsModel model)
    {
        devices.Children.Clear();
        if (model.Devices.Count == 0) devices.Children.Add(Parts.Text(T[TextKeys.KpiNoJobs], 13, brush: P.SecondaryText));
        var most = model.Devices.Count == 0 ? 0 : model.Devices.Max(d => d.Share);
        foreach (var usage in model.Devices.Take(MostRows))
        {
            var row = Parts.Columns(Parts.Px(160 * Ui.Scale), Parts.Star, Parts.Px(200 * Ui.Scale));
            row.ColumnSpacing = 14;
            row.Height = 24 * Ui.Scale;
            row.Children.Add(Parts.Mono(usage.Name, 13, usage.Jobs > 0 ? P.Text : P.SecondaryText));
            if (usage.Share > 0) row.Children.Add(Bar(usage.Share / most).At(1));
            var words = Parts.Text(usage.Jobs > 0 ? T.Length(usage.Compute) + Texts.Separator + T.JobCount(usage.Jobs) + Texts.Separator + T.Percent(usage.Share * 100)
                : T[TextKeys.StatsUnused], 13, brush: P.SecondaryText).At(2);
            words.HorizontalAlignment = HorizontalAlignment.Right;
            row.Children.Add(words);
            ToolTipService.SetToolTip(words, T.UsageDetail(usage, model));
            devices.Children.Add(Opens(row, usage.Name, usage.Jobs > 0, new HistoryFilter(null, usage.Name, null, HistoryFilter.RangeOf(model.Span))));
        }
        if (model.Devices.Count > MostRows) devices.Children.Add(Parts.Text(T.MoreRows(model.Devices.Count - MostRows), 12, brush: P.SecondaryText));
    }

    private Grid Bar(double share)
    {
        var track = new Grid { Height = 8, VerticalAlignment = VerticalAlignment.Center };
        share = Math.Clamp(share, 0.005, 1);
        track.ColumnDefinitions.Add(new ColumnDefinition { Width = Parts.Stars(share), MinWidth = 3 });
        track.ColumnDefinitions.Add(new ColumnDefinition { Width = Parts.Stars(1 - share) });
        track.Children.Add(new Border { Background = P.Accent, CornerRadius = new CornerRadius(3) });
        return track;
    }

    /// <summary>A row that opens its runs in the history; without runs it is no button.</summary>
    private FrameworkElement Opens(Grid row, string name, bool has, HistoryFilter filter)
    {
        if (!has)
        {
            row.Margin = new Thickness(0, 4, 0, 4);
            return row;
        }
        var button = Parts.RowButton(row, name, P, new Thickness(6, 4, 6, 4));
        button.Margin = new Thickness(-6, 0, -6, 0);
        ToolTipService.SetToolTip(button, T[TextKeys.StatsShowRuns]);
        button.Click += (_, _) => Ctx.Actions.ShowHistory(filter);
        return button;
    }

    // MARK: Projects

    /// <summary>A column of the table: its title, its share of the width and what it shows.</summary>
    private sealed record Column(string Title, double Width, Func<ProjectSummary, FrameworkElement> Cell);

    private IEnumerable<Column> Columns()
    {
        TextBlock Words(string? text) => Parts.Text(text ?? "–", 13, brush: P.SecondaryText);
        yield return new Column(TextKeys.ColumnProject, 2.4, s => Parts.Mono(s.Project, 13, P.Text));
        yield return new Column(TextKeys.StatsRuns, 0.8, s => Words(s.Runs.ToString("N0", T.Culture)));
        yield return new Column(TextKeys.StatsSuccess, 0.9, s =>
        {
            var words = Words(s.SuccessShare is { } share ? T.Percent(share * 100) : null);
            if (s.Failed > 0) ToolTipService.SetToolTip(words, string.Format(T.Culture, T[TextKeys.KpiFailed], s.Failed));
            return words;
        });
        yield return new Column(TextKeys.StatsTypical, 1.3, s =>
        {
            var words = Words(s.Typical is { } typical ? T.Length(typical) : null);
            if (s.Compared is { } job) ToolTipService.SetToolTip(words, job);
            return words;
        });
        if (!narrow) yield return new Column(TextKeys.StatsFastest, 1.3, s => s.Fastest is { } device ? Parts.Mono(device, 13, P.SecondaryText) : Words(null));
        yield return new Column(TextKeys.StatsLastRun, 1.4, s => Words(s.LastActivity is { } at ? T.DateAndTime(at, DateTimeOffset.Now) : null));
    }

    private Grid Line(Func<Column, FrameworkElement> cell, string? arrow)
    {
        var row = new Grid { ColumnSpacing = 12 };
        row.ColumnDefinitions.Add(new ColumnDefinition { Width = Parts.Px(12 * Ui.Scale) });
        if (arrow is not null) row.Children.Add(Parts.Glyph(arrow, 9, P.SecondaryText));
        foreach (var column in Columns())
        {
            row.ColumnDefinitions.Add(new ColumnDefinition { Width = Parts.Stars(column.Width) });
            row.Children.Add(cell(column).At(row.ColumnDefinitions.Count - 1));
        }
        return row;
    }

    private void RenderProjects(IReadOnlyList<Job> jobs, StatisticsSpan wanted)
    {
        projects.Children.Clear();
        var list = ProjectsPage.Build(jobs);
        if (list.Count == 0)
        {
            var none = Parts.Text(T[TextKeys.StatsProjectsEmpty], 13, brush: P.SecondaryText);
            none.Margin = new Thickness(0, 12, 0, 0);
            projects.Children.Add(none);
            return;
        }
        var head = Line(c => Parts.Text(T[c.Title], 12, brush: P.SecondaryText), null);
        head.Padding = new Thickness(0, 8, 0, 6);
        projects.Children.Add(head);
        foreach (var project in list)
        {
            projects.Children.Add(Parts.Hairline(P));
            var open = Opened.Contains(project.Project);
            var button = Parts.RowButton(Line(c => c.Cell(project), open ? Glyphs.Down : Glyphs.Right), project.Project, P, new Thickness(6, 8, 6, 8));
            button.Margin = new Thickness(-6, 1, -6, 1);
            button.Click += (_, _) =>
            {
                if (!Opened.Remove(project.Project)) Opened.Add(project.Project);
                RenderProjects(jobs, wanted);
            };
            projects.Children.Add(button);
            if (open) projects.Children.Add(Details(project, wanted));
        }
        // More runs than one page holds: say that the figures come from the newest ones.
        if (jobs.Count >= PageData.MostJobs)
        {
            var newest = Parts.Wrapping(string.Format(T.Culture, T[TextKeys.ProjectsNewest], jobs.Count), 12, P.SecondaryText);
            newest.Margin = new Thickness(0, 10, 0, 0);
            projects.Children.Add(newest);
        }
    }

    /// <summary>Under an open project: how long its most compared job takes on each device, and its last runs.</summary>
    private Grid Details(ProjectSummary project, StatisticsSpan wanted)
    {
        var body = Parts.Columns(Parts.Star, Parts.Star);
        body.ColumnSpacing = 40;
        body.Margin = new Thickness(24 * Ui.Scale, 4, 0, 16);

        var medians = new StackPanel { Spacing = 6 };
        medians.Children.Add(new NameLine(Parts.Text(T[TextKeys.ProjectsMedian], 12, brush: P.SecondaryText),
            project.Compared is { } job ? Parts.Mono(job, 12, P.SecondaryText) : null));
        if (project.MedianByDevice.Count == 0) medians.Children.Add(Parts.Text("–", 13, brush: P.SecondaryText));
        var most = project.MedianByDevice.Count == 0 ? TimeSpan.Zero : project.MedianByDevice.Max(d => d.Time);
        foreach (var median in project.MedianByDevice)
        {
            var row = Parts.Columns(Parts.Px(110 * Ui.Scale), Parts.Star, Parts.Px(90 * Ui.Scale));
            row.ColumnSpacing = 10;
            row.Children.Add(Parts.Mono(median.Device, 13, P.Text, project.Fastest == median.Device ? FontWeights.SemiBold : null));
            if (most > TimeSpan.Zero) row.Children.Add(Bar(median.Time / most).At(1));
            var time = Parts.Text(T.Length(median.Time), 13, brush: P.SecondaryText).At(2);
            time.HorizontalAlignment = HorizontalAlignment.Right;
            row.Children.Add(time);
            medians.Children.Add(row);
        }
        body.Children.Add(medians);

        var runs = new StackPanel().At(1);
        var caption = Parts.Text(T[TextKeys.ProjectsLastRuns], 12, brush: P.SecondaryText);
        caption.Margin = new Thickness(0, 0, 0, 2);
        runs.Children.Add(caption);
        var now = DateTimeOffset.Now;
        foreach (var run in project.LastRuns)
            runs.Children.Add(CompactRow(run, T.Place(run), run.Finished is { } at ? T.DateAndTime(at, now) : ""));
        var all = Parts.Button(T[TextKeys.StatsShowRuns], P, quiet: true);
        all.Margin = new Thickness(-13, 2, 0, 0);
        all.HorizontalAlignment = HorizontalAlignment.Left;
        all.Click += (_, _) => Ctx.Actions.ShowHistory(new HistoryFilter(project.Project, null, null, HistoryFilter.RangeOf(wanted)));
        runs.Children.Add(all);
        body.Children.Add(runs);
        return body;
    }
}
