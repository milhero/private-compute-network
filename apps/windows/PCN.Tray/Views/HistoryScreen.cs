using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using PCN.Core.Display;
using PCN.Core.Models;
using PCN.Core.State;

namespace PCN.Tray.Views;

/// <summary>
/// Every run, newest first, filtered by project, device, state and time, loaded a page at a time
/// while scrolling. Above the table the timeline of one chosen day. A click opens the log.
/// </summary>
internal sealed class HistoryScreen : Screen
{
    private const int PageSize = 50;
    private static readonly JobState[] States =
        [JobState.Succeeded, JobState.Failed, JobState.Cancelled, JobState.TimedOut, JobState.Lost, JobState.Running, JobState.Queued];

    private readonly ComboBox project = new() { MinWidth = 150, MaxWidth = 260 };
    private readonly ComboBox device = new() { MinWidth = 140, MaxWidth = 260 };
    private readonly ComboBox state = new() { MinWidth = 140 };
    private readonly ComboBox range = new() { MinWidth = 140 };
    private readonly CalendarDatePicker day = new();
    private readonly TextBlock dayTitle;
    private readonly StackPanel timeline = new() { Spacing = 14 };
    private readonly StackPanel table = new();
    private readonly Button more;
    private readonly LogPane log;
    private readonly HashSet<string> projects = [];
    private string? next;
    private bool loading;
    private bool syncing;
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
        foreach (var key in new[] { TextKeys.RangeToday, TextKeys.RangeWeek, TextKeys.RangeMonth, TextKeys.RangeAll }) range.Items.Add(T[key]);
        range.SelectedIndex = (int)HistoryFilter.Default.Range;
        AutomationProperties.SetName(range, T[TextKeys.ColumnStart]);
        foreach (var box in new[] { project, device, state, range })
            box.SelectionChanged += (_, _) =>
            {
                if (!syncing) Restart();
            };

        day.Date = DateTimeOffset.Now.Date;
        // Dates in the picker follow the app's format setting like every other date in the window.
        day.Language = T.Culture.Name;
        day.DateFormat = DatePattern.ForPicker(T.Culture);
        day.FirstDayOfWeek = T.Culture.DateTimeFormat.FirstDayOfWeek == System.DayOfWeek.Sunday
            ? Windows.Globalization.DayOfWeek.Sunday
            : Windows.Globalization.DayOfWeek.Monday;
        day.DateChanged += (_, _) => LoadDay();

        more = Parts.Button(T[TextKeys.LoadMore], P, quiet: true);
        more.HorizontalAlignment = HorizontalAlignment.Center;
        more.Margin = new Thickness(0, 10, 0, 0);
        more.Click += (_, _) => LoadPage();
        more.Visibility = Visibility.Collapsed;

        var filters = Parts.Stack(10, Orientation.Horizontal, project, device, state, range);
        var timelineHeader = Parts.Columns(Parts.Star, Parts.Auto);
        dayTitle = Parts.Text("", 13, FontWeights.Medium, P.SecondaryText);
        var titles = Parts.Stack(10, Orientation.Horizontal, dayTitle, Parts.Text(T[TextKeys.TimelineHint], 12, brush: P.TertiaryText));
        titles.VerticalAlignment = VerticalAlignment.Center;
        timelineHeader.Children.Add(titles);
        timelineHeader.Children.Add(day.At(1));
        var timelineCard = Parts.Card(P, Parts.Stack(12, Orientation.Vertical, timelineHeader, timeline));

        var tableCard = Parts.Card(P, Parts.Stack(0, Orientation.Vertical, HeaderRowOfTable(), table, more), new Thickness(18, 10, 18, 12));
        Scroller.Content = Parts.Stack(Ui.Gap, Orientation.Vertical, timelineCard, filters, tableCard);
        Scroller.ViewChanged += (_, _) =>
        {
            if (next is not null && !loading && Scroller.VerticalOffset > Scroller.ScrollableHeight - 240) LoadPage();
        };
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

    /// <summary>A finished job: the day's timeline is redrawn; the table only while it is scrolled to the top, so reading is not interrupted.</summary>
    public override void Refresh()
    {
        LoadDay();
        if (Scroller.VerticalOffset < 40) Restart();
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

    private HistoryFilter Filter() => new(
        project.SelectedIndex > 0 ? project.SelectedItem as string : null,
        device.SelectedIndex > 0 ? device.SelectedItem as string : null,
        state.SelectedIndex > 0 ? States[state.SelectedIndex - 1] : null,
        (HistoryRange)Math.Max(0, range.SelectedIndex));

    private void Restart()
    {
        generation++;
        next = null;
        loading = false;
        table.Children.Clear();
        LoadPage(first: true);
    }

    private void LoadPage(bool first = false)
    {
        if (loading || (!first && next is null)) return;
        loading = true;
        var mine = generation;
        var query = Filter().ToQuery(DateTimeOffset.Now, Ctx.Data.Zone, first ? null : next, PageSize);
        Load(() => Ctx.Data.Api.GetJobsAsync(query),
            page =>
            {
                if (mine != generation) return;
                loading = false;
                foreach (var job in page) if (job.Spec.Project.Length > 0) projects.Add(job.Spec.Project);
                foreach (var row in HistoryPage.Rows(page, DateTimeOffset.Now))
                {
                    table.Children.Add(Parts.Hairline(P));
                    table.Children.Add(Row(row));
                }
                next = HistoryPage.NextBefore(page, PageSize);
                more.Visibility = next is null ? Visibility.Collapsed : Visibility.Visible;
                if (first && page.Count == 0)
                {
                    var none = Parts.Text(T[TextKeys.HistoryEmpty], 12.5, brush: P.TertiaryText);
                    none.Margin = new Thickness(0, 12, 0, 6);
                    table.Children.Add(none);
                }
            },
            message =>
            {
                if (mine != generation) return;
                loading = false;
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

    private static readonly GridLength[] Widths =
        [Parts.Stars(2), Parts.Stars(1.4), Parts.Stars(1.2), Parts.Stars(1.4), Parts.Stars(0.9), Parts.Stars(1.2)];

    private Grid HeaderRowOfTable()
    {
        var row = Parts.Columns(Widths);
        row.ColumnSpacing = 12;
        row.Padding = new Thickness(0, 4, 0, 8);
        var keys = new[] { TextKeys.ColumnJob, TextKeys.ColumnProject, TextKeys.ColumnDevice, TextKeys.ColumnStart, TextKeys.ColumnDuration, TextKeys.ColumnStatus };
        for (var i = 0; i < keys.Length; i++) row.Children.Add(Parts.Text(T[keys[i]], 12, FontWeights.Medium, P.TertiaryText).At(i));
        return row;
    }

    private Button Row(HistoryRow r)
    {
        var job = r.Job;
        var row = Parts.Columns(Widths);
        row.ColumnSpacing = 12;
        row.Children.Add(Parts.Mono(Texts.JobTitle(job), 12.5, P.Text).At(0));
        row.Children.Add(Parts.Text(job.Spec.Project, 12.5, brush: P.SecondaryText).At(1));
        row.Children.Add(Parts.Mono(job.Device ?? "–", 12.5, P.SecondaryText).At(2));
        row.Children.Add(Parts.Text(r.Start is { } start ? T.DateAndTime(start) : "–", 12.5, brush: P.SecondaryText).At(3));
        row.Children.Add(Parts.Text(r.Duration is { } d ? T.Length(d) : "–", 12.5, brush: P.SecondaryText).At(4));
        var status = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 7 }.At(5);
        status.Children.Add(Parts.Dot(P.For(job.State)));
        status.Children.Add(Parts.Text(T.StateName(job.State), 12.5, brush: P.Text));
        row.Children.Add(status);
        if (job.Error is { Length: > 0 } error) ToolTipService.SetToolTip(row, error);
        var button = Parts.RowButton(row, Texts.JobName(job), P, new Thickness(6, 7, 6, 7));
        button.Margin = new Thickness(-6, 0, -6, 0);
        button.Click += (_, _) => log.Show(job);
        return button;
    }
}
