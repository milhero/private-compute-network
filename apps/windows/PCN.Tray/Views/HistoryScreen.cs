using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using PCN.Core.Display;
using PCN.Core.Models;
using PCN.Core.State;

namespace PCN.Tray.Views;

/// <summary>
/// Every run, newest first, filtered by project, device, state and time, in numbered pages. Above the table the timeline of one chosen day. A click opens the log.
/// </summary>
internal sealed class HistoryScreen : Screen
{
    /// <summary>As many as fit in the window at its first size, with the page numbers below them.</summary>
    private const int PageSize = 15;
    /// <summary>The most rows the hub gives at once; one answer is enough to number the pages.</summary>
    private const int Chunk = 1000;
    private const double NarrowWidth = 640;
    private static readonly JobState[] States =
        [JobState.Succeeded, JobState.Failed, JobState.Cancelled, JobState.TimedOut, JobState.Lost, JobState.Running, JobState.Queued];

    private readonly ComboBox project = new();
    private readonly ComboBox device = new();
    private readonly ComboBox state = new();
    private readonly ComboBox range = new();
    private readonly CalendarDatePicker day = new();
    private readonly TextBlock dayTitle;
    private readonly StackPanel timeline = new() { Spacing = 14 };
    private readonly Grid filters = new() { ColumnSpacing = 10, RowSpacing = 10 };
    private readonly Border tableHead = new();
    private readonly StackPanel table = new();
    /// <summary>Every row the hub gave so far; the table shows the open page of them.</summary>
    private readonly List<HistoryRow> rows = [];
    private int number = 1;
    private readonly PagerView pager;
    private readonly LogPane log;
    private readonly HashSet<string> projects = [];
    private string? next;
    private bool loading;
    private bool syncing;
    private bool? narrow;
    private int generation;

    public HistoryScreen(ViewContext ctx) : base(ctx, ctx.Texts[TextKeys.NavHistory])
    {
        ColumnDefinitions.Add(new ColumnDefinition { Width = Parts.Star });
        ColumnDefinitions.Add(new ColumnDefinition { Width = Parts.Auto });
        log = new LogPane(ctx).At(1);
        Grid.SetRowSpan(log, 2);
        Children.Add(log);

        Fill(project, T[TextKeys.FilterAllProjects], TextKeys.ColumnProject);
        Fill(device, T[TextKeys.FilterAllDevices], TextKeys.ColumnDevice);
        Fill(state, T[TextKeys.FilterAllStates], TextKeys.ColumnStatus);
        foreach (var s in States) state.Items.Add(T.StateName(s));
        foreach (var key in new[] { TextKeys.RangeToday, TextKeys.RangeThreeDays, TextKeys.RangeWeek, TextKeys.RangeMonth, TextKeys.RangeAll }) range.Items.Add(T[key]);
        range.SelectedIndex = (int)HistoryFilter.Default.Range;
        AutomationProperties.SetName(range, T[TextKeys.ColumnStart]);
        foreach (var box in new[] { project, device, state, range })
        {
            box.HorizontalAlignment = HorizontalAlignment.Stretch;
            filters.Children.Add(box);
            box.SelectionChanged += (_, _) =>
            {
                if (!syncing) Restart();
            };
        }

        day.Date = DateTimeOffset.Now.Date;
        // Dates in the picker follow the app's format setting like every other date in the window.
        day.Language = T.Culture.Name;
        day.DateFormat = DatePattern.ForPicker(T.Culture);
        day.FirstDayOfWeek = T.Culture.DateTimeFormat.FirstDayOfWeek == System.DayOfWeek.Sunday
            ? Windows.Globalization.DayOfWeek.Sunday
            : Windows.Globalization.DayOfWeek.Monday;
        day.DateChanged += (_, _) => LoadDay();

        pager = new PagerView(P, T);
        pager.Chosen += (_, wanted) => Open(wanted);

        var timelineHeader = Parts.Columns(Parts.Star, Parts.Auto);
        dayTitle = Parts.Text("", 13, FontWeights.Medium, P.SecondaryText);
        var titles = Parts.Stack(10, Orientation.Horizontal, dayTitle, Parts.Text(T[TextKeys.TimelineHint], 12, brush: P.TertiaryText));
        titles.VerticalAlignment = VerticalAlignment.Center;
        timelineHeader.Children.Add(titles);
        timelineHeader.Children.Add(day.At(1));
        var timelineCard = Parts.Card(P, Parts.Stack(12, Orientation.Vertical, timelineHeader, timeline));

        var tableCard = Parts.Card(P, Parts.Stack(0, Orientation.Vertical, tableHead, table, pager), new Thickness(18, 10, 18, 12));
        Body = Parts.Stack(Ui.Gap, Orientation.Vertical, timelineCard, filters, tableCard);
        Arrange(false);
        Scroller.SizeChanged += (_, e) => Arrange(e.NewSize.Width < NarrowWidth);
    }

    /// <summary>
    /// Beside an open log there is room for half the page: the filters take two rows, and the table
    /// keeps the columns that tell the runs apart. The rest is in the log's details.
    /// </summary>
    private void Arrange(bool tight)
    {
        if (narrow == tight) return;
        narrow = tight;
        filters.ColumnDefinitions.Clear();
        filters.RowDefinitions.Clear();
        var columns = tight ? 2 : 4;
        for (var i = 0; i < columns; i++) filters.ColumnDefinitions.Add(new ColumnDefinition { Width = Parts.Star, MaxWidth = tight ? double.PositiveInfinity : 190 });
        for (var i = 0; i < 4 / columns; i++) filters.RowDefinitions.Add(new RowDefinition { Height = Parts.Auto });
        for (var i = 0; i < filters.Children.Count; i++)
        {
            Grid.SetColumn((FrameworkElement)filters.Children[i], i % columns);
            Grid.SetRow((FrameworkElement)filters.Children[i], i / columns);
        }
        tableHead.Child = HeaderRowOfTable();
        if (rows.Count > 0) ShowPage();
    }

    /// <summary>Turns to a page and back to the top of the table; past the last known row the hub is asked for more.</summary>
    private void Open(int wanted)
    {
        if (wanted > Pages.Count(rows.Count, PageSize) && next is not null)
        {
            LoadRows(then: wanted);
            return;
        }
        number = Math.Clamp(wanted, 1, Pages.Count(rows.Count, PageSize));
        ShowPage();
        Scroller.ChangeView(null, filters.TransformToVisual(Body).TransformPoint(default).Y, null, disableAnimation: true);
    }

    private void ShowPage()
    {
        table.Children.Clear();
        foreach (var row in rows.Skip((number - 1) * PageSize).Take(PageSize))
        {
            table.Children.Add(Parts.Hairline(P));
            table.Children.Add(Row(row));
        }
        pager.Show(number, PageSize, rows.Count, next is not null, narrow == true);
    }

    private static void Fill(ComboBox box, string all, string name)
    {
        box.Items.Add(all);
        box.SelectedIndex = 0;
        AutomationProperties.SetName(box, name);
    }

    public void ShowLog(Job job) => log.Show(job);

    public override void Leave() => log.Hide();

    public override void Reload()
    {
        RefreshChoices(Ctx.Model.State);
        LoadDay();
        Restart();
    }

    public override void Render(NetworkState s, DateTimeOffset now) => RefreshChoices(s);

    /// <summary>A finished job: the day's timeline is redrawn; the table only on its first page, so reading is not interrupted.</summary>
    public override void Refresh()
    {
        LoadDay();
        if (number == 1) Restart();
    }

    /// <summary>Projects and devices seen so far; the chosen ones stay chosen.</summary>
    private void RefreshChoices(NetworkState s)
    {
        foreach (var job in s.Jobs) if (job.Spec.Project.Length > 0) projects.Add(job.Spec.Project);
        Sync(project, projects.Order(StringComparer.OrdinalIgnoreCase));
        Sync(device, s.Devices.Select(d => d.Name).Order(StringComparer.OrdinalIgnoreCase));
    }

    private void Sync(ComboBox box, IEnumerable<string> names)
    {
        var chosen = box.SelectedIndex > 0 ? box.SelectedItem as string : null;
        var wanted = names.ToList();
        // A chosen name that is gone (a device removed) stays in the list, so the filter keeps working.
        if (chosen is not null && !wanted.Contains(chosen)) wanted.Add(chosen);
        var current = box.Items.Skip(1).Cast<string>().ToList();
        if (current.SequenceEqual(wanted)) return;
        syncing = true;
        try
        {
            while (box.Items.Count > 1) box.Items.RemoveAt(box.Items.Count - 1);
            foreach (var name in wanted) box.Items.Add(name);
            box.SelectedItem = chosen ?? box.Items[0];
        }
        finally
        {
            syncing = false;
        }
    }

    /// <summary>Sets the filters; the page loads what they name when it opens.</summary>
    public void Choose(HistoryFilter filter)
    {
        if (filter.Project is { } name) projects.Add(name);
        RefreshChoices(Ctx.Model.State);
        syncing = true;
        try
        {
            Pick(project, filter.Project);
            Pick(device, filter.Device);
            state.SelectedIndex = filter.State is { } s ? Array.IndexOf(States, s) + 1 : 0;
            range.SelectedIndex = (int)filter.Range;
        }
        finally
        {
            syncing = false;
        }
    }

    private static void Pick(ComboBox box, string? name)
    {
        // A device that left the network has no entry of its own any more.
        if (name is not null && !box.Items.Contains(name)) box.Items.Add(name);
        if (name is null) box.SelectedIndex = 0;
        else box.SelectedItem = name;
    }

    private HistoryFilter Filter() => new(
        project.SelectedIndex > 0 ? project.SelectedItem as string : null,
        device.SelectedIndex > 0 ? device.SelectedItem as string : null,
        state.SelectedIndex > 0 ? States[state.SelectedIndex - 1] : null,
        (HistoryRange)Math.Max(0, range.SelectedIndex));

    /// <summary>The rows on screen stay until the new ones are there, so the table does not blink.</summary>
    private void Restart()
    {
        generation++;
        next = null;
        loading = false;
        LoadRows();
    }

    /// <summary>The newest rows, or with <paramref name="then"/> the ones after the last known, to open that page of them.</summary>
    private void LoadRows(int? then = null)
    {
        if (loading) return;
        loading = true;
        var mine = generation;
        var query = Filter().ToQuery(DateTimeOffset.Now, Ctx.Data.Zone, then is null ? null : next, Chunk);
        Load(() => Ctx.Data.Api.GetJobsAsync(query),
            page =>
            {
                if (mine != generation) return;
                loading = false;
                if (then is null)
                {
                    rows.Clear();
                    number = 1;
                }
                foreach (var job in page) if (job.Spec.Project.Length > 0) projects.Add(job.Spec.Project);
                rows.AddRange(HistoryPage.Rows(page, DateTimeOffset.Now));
                next = HistoryPage.NextBefore(page, Chunk);
                if (then is { } wanted)
                {
                    Open(wanted);
                    return;
                }
                ShowPage();
                if (rows.Count == 0)
                {
                    var none = Parts.Text(T[TextKeys.HistoryEmpty], 12.5, brush: P.TertiaryText);
                    none.HorizontalAlignment = HorizontalAlignment.Center;
                    none.Margin = new Thickness(0, 28, 0, 24);
                    table.Children.Add(Parts.Hairline(P));
                    table.Children.Add(none);
                }
            },
            message =>
            {
                if (mine != generation) return;
                loading = false;
                if (then is null)
                {
                    rows.Clear();
                    next = null;
                    number = 1;
                }
                ShowPage();
                table.Children.Add(Failure(message));
            });
    }

    private void LoadDay()
    {
        var date = (day.Date ?? DateTimeOffset.Now).Date;
        dayTitle.Text = date == DateTime.Today ? T[TextKeys.TimelineToday] : string.Format(T.Culture, T[TextKeys.TimelineDay], date.ToString("d", T.Culture));
        var from = Zones.Instant(date, Ctx.Data.Zone);
        var to = Zones.Instant(date.AddDays(1), Ctx.Data.Zone);
        // From a day earlier: a job started the evening before that ran into this day belongs on it.
        Load(() => Ctx.Data.JobsAsync(new JobQuery { Since = from.AddDays(-1), Until = to, Limit = 1000 }),
            jobs =>
            {
                timeline.Children.Clear();
                var model = Timeline.Build(jobs, Ctx.Model.State.Devices, from, to, DateTimeOffset.Now, Ctx.Data.Zone);
                timeline.Children.Add(new TimelineChart(model, P, T, ShowLog));
            },
            message =>
            {
                timeline.Children.Clear();
                timeline.Children.Add(Failure(message));
            },
            kind: "day");
    }

    /// <summary>A column of the table: its share of the width on a wide and on a narrow page (0: left out).</summary>
    private sealed record Column(string Title, double Wide, double Narrow, Func<HistoryRow, FrameworkElement> Cell);

    private IEnumerable<(Column Column, int Index)> Columns() => new Column[]
    {
        new(TextKeys.ColumnJob, 2, 2, r => Parts.Mono(Texts.JobTitle(r.Job), 12.5, P.Text)),
        new(TextKeys.ColumnProject, 1.4, 0, r => Parts.Text(r.Job.Spec.Project, 12.5, brush: P.SecondaryText)),
        new(TextKeys.ColumnDevice, 1.2, 1, r => Parts.Mono(r.Job.Device ?? "–", 12.5, P.SecondaryText)),
        new(TextKeys.ColumnStart, 1.4, 1.8, r => Parts.Text(r.Start is { } start ? T.DateAndTime(start, DateTimeOffset.Now) : "–", 12.5, brush: P.SecondaryText)),
        new(TextKeys.ColumnDuration, 0.9, 0, r => Parts.Text(r.Duration is { } d ? T.Length(d) : "–", 12.5, brush: P.SecondaryText)),
        new(TextKeys.ColumnStatus, 1.2, 2, r => Parts.Stack(7, Orientation.Horizontal, Parts.Dot(P.For(r.Job.State)), Parts.Text(T.StateName(r.Job.State), 12.5, brush: P.Text))),
    }.Where(c => narrow != true || c.Narrow > 0).Select((c, i) => (c, i));

    private Grid TableRow(Func<Column, FrameworkElement> cell)
    {
        var row = new Grid { ColumnSpacing = 12 };
        foreach (var (column, i) in Columns())
        {
            row.ColumnDefinitions.Add(new ColumnDefinition { Width = Parts.Stars(narrow == true ? column.Narrow : column.Wide) });
            row.Children.Add(cell(column).At(i));
        }
        return row;
    }

    private Grid HeaderRowOfTable()
    {
        var row = TableRow(c => Parts.Text(T[c.Title], 12, FontWeights.Medium, P.TertiaryText));
        row.Padding = new Thickness(0, 4, 0, 8);
        return row;
    }

    private Button Row(HistoryRow r)
    {
        var job = r.Job;
        var row = TableRow(c => c.Cell(r));
        if (job.Error is { Length: > 0 } error) ToolTipService.SetToolTip(row, error);
        var button = Parts.RowButton(row, Texts.JobName(job), P, new Thickness(6, 7, 6, 7));
        button.Margin = new Thickness(-6, 0, -6, 0);
        button.Click += (_, _) => log.Show(job);
        return button;
    }
}
