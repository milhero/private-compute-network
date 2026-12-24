using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Controls.Primitives;
using Microsoft.UI.Xaml.Media;
using PCN.Core.Display;
using PCN.Core.LocalApi;
using PCN.Core.Models;
using PCN.Core.State;

namespace PCN.Tray.Views;

/// <summary>
/// The first page: in one sentence whether all is well, what failed, what each device does, what
/// waits and where to, and the day so far. A click on a job opens its log beside the page.
/// </summary>
internal sealed class NowScreen : Screen
{
    private const int FailuresShown = 3;
    private const int QueueShown = 8;
    /// <summary>From this many waiting jobs on, the queue is read by project.</summary>
    private const int GroupFrom = 10;
    private const double NarrowWidth = 720;
    private static readonly TimeSpan TimelineEvery = TimeSpan.FromSeconds(30);

    private readonly TextBlock summary;
    private readonly Border failures;
    private readonly StackPanel devices = new();
    private readonly StackPanel queue = new();
    private readonly TextBlock queueCount;
    private readonly StackPanel queueSection;
    private readonly StackPanel timeline = new() { Margin = new Thickness(0, 12, 0, 0) };
    private readonly LogPane log;

    /// <summary>What moves in rows that stay: clocks, bars, reasons.</summary>
    private readonly List<Action<NowModel, DateTimeOffset>> live = [];
    /// <summary>Why the hub refused a change to a job, shown in its row until the next try.</summary>
    private readonly Dictionary<string, string> refused = [];

    private IReadOnlyList<Job> earlier = [];
    private bool complete;
    private string? problem;
    private DateTime loadedDay;
    private DateTimeOffset drawnTimeline;
    private string shown = "", shownTimeline = "";
    private bool allQueued, narrow;
    /// <summary>Open menus and panels hang on buttons of the rows; while one is open, the rows stay.</summary>
    private int held;

    public NowScreen(ViewContext ctx) : base(ctx, "")
    {
        ColumnDefinitions.Add(new ColumnDefinition { Width = Parts.Star });
        ColumnDefinitions.Add(new ColumnDefinition { Width = Parts.Auto });
        log = new LogPane(ctx).At(1);
        Grid.SetRowSpan(log, 2);
        Children.Add(log);

        summary = Parts.Text("", 13, brush: P.SecondaryText);
        HeaderRow.RowDefinitions.Add(new RowDefinition { Height = Parts.Auto });
        HeaderRow.RowDefinitions.Add(new RowDefinition { Height = Parts.Auto });
        HeaderRow.RowSpacing = 4;
        HeaderRow.Children.Add(summary.At(0, 1).Span(2));

        failures = Parts.Card(P, padding: new Thickness(16, 6, 10, 6));
        failures.Visibility = Visibility.Collapsed;
        queueCount = Parts.Text("", 13, brush: P.SecondaryText);
        queueSection = Parts.Section(T[TextKeys.Queue], P, queue, queueCount);
        Body = Parts.Stack(28, Orientation.Vertical, failures,
            Parts.Section(T[TextKeys.Devices], P, devices),
            queueSection,
            Parts.Section(T[TextKeys.PeriodToday], P, timeline));
        Scroller.SizeChanged += (_, e) =>
        {
            if (narrow == e.NewSize.Width < NarrowWidth) return;
            narrow = !narrow;
            Redraw();
        };
    }

    public void ShowLog(Job job) => log.Show(job);

    public override void Leave() => log.Hide();

    public override void Reload()
    {
        var now = DateTimeOffset.Now;
        var (midnight, _) = Zones.Day(now, Ctx.Data.Zone);
        loadedDay = midnight.Date;
        const int most = 1000;
        // From a day earlier: a job started before midnight can end today, and a failure stays open for a day.
        Load(() => Ctx.Data.JobsAsync(new JobQuery { Since = midnight.AddDays(-1), Limit = most }),
            jobs =>
            {
                (earlier, complete, problem) = (jobs, jobs.Count < most, null);
                shownTimeline = "";
                Redraw();
            },
            message =>
            {
                (complete, problem) = (false, message);
                shownTimeline = "";
                Redraw();
            },
            kind: "today");
    }

    private void Redraw()
    {
        shown = "";
        Render(Ctx.Model.State, DateTimeOffset.Now);
    }

    public override void Render(NetworkState state, DateTimeOffset now)
    {
        var model = Now.Build(state, earlier, complete, Ctx.Settings.Current.Settled, now, Ctx.Data.Zone);
        var known = state.Connection == ConnectionState.Connected && state.HubReachable;
        Title.Text = T.Headline(model, state);
        summary.Text = T.Summary(model, state);
        RenderTimeline(state, now);

        // Rows are built anew only when something in them changed place; what merely moves is updated,
        // so a button is not replaced under the pointer.
        var key = string.Join(",", model.Failures.Select(j => j.Id))
            + "|" + string.Join(",", model.Devices.Select(d => d.Device.Name + d.State + T.ExtensionMark(d.Device, now) + string.Concat(d.Jobs.Select(j => j.Job.Id + j.Job.State))))
            + "|" + string.Join(",", model.Queue.Select(q => q.Job.Id + q.Stuck + T.PlacementNote(q.Job) + refused.ContainsKey(q.Job.Id)))
            + "|" + known + state.Connection + state.OffersSetup;
        if (key != shown && held == 0)
        {
            shown = key;
            live.Clear();
            RenderFailures(model, now);
            RenderDevices(model, state, now);
            RenderQueue(model, state, now);
        }
        foreach (var update in live) update(model, now);
    }

    public override void Tick(DateTimeOffset now)
    {
        // After midnight "today" is a new day.
        if (TimeZoneInfo.ConvertTime(now, Ctx.Data.Zone).Date != loadedDay)
        {
            Reload();
            return;
        }
        Render(Ctx.Model.State, now);
    }

    // MARK: What failed

    private void RenderFailures(NowModel model, DateTimeOffset now)
    {
        failures.Visibility = model.Failures.Count > 0 ? Visibility.Visible : Visibility.Collapsed;
        var rows = new StackPanel();
        foreach (var job in model.Failures.Take(FailuresShown))
        {
            if (rows.Children.Count > 0) rows.Children.Add(Parts.Hairline(P));
            rows.Children.Add(Failed(job, now));
        }
        if (model.Failures.Count > 1)
        {
            var all = Parts.Button(T[TextKeys.NowSettleAll], P, quiet: true).At(1);
            all.Click += (_, _) => Settle(model.Failures.Select(j => j.Id).ToList());
            var footer = Parts.Columns(Parts.Star, Parts.Auto);
            var hidden = model.Failures.Count - FailuresShown;
            if (hidden > 0) footer.Children.Add(Parts.Text(T.MoreRows(hidden), 13, brush: P.SecondaryText));
            footer.Children.Add(all);
            rows.Children.Add(Parts.Hairline(P));
            rows.Children.Add(footer);
        }
        failures.Child = rows;
    }

    private Grid Failed(Job job, DateTimeOffset now)
    {
        var row = Parts.Columns(Parts.Auto, Parts.Star, Parts.Auto, Parts.Auto);
        row.ColumnSpacing = 10;
        row.MinHeight = 40 * Ui.Scale;
        row.Children.Add(new StateMark(P, Mark.Failed));
        row.Children.Add(new NameLine(JobName(job), Parts.Text(T.FailureDetail(job, now), 13, brush: P.SecondaryText), 10).At(1));
        var view = Parts.Button(T[TextKeys.NowViewLog], P).At(2);
        view.Click += (_, _) => log.Show(job);
        row.Children.Add(view);
        var settle = Parts.Button(T[TextKeys.NowSettle], P, quiet: true).At(3);
        ToolTipService.SetToolTip(settle, T[TextKeys.NowSettleDetail]);
        settle.Click += (_, _) => Settle([job.Id]);
        row.Children.Add(settle);
        return row;
    }

    private void Settle(IReadOnlyList<string> jobs)
    {
        Ctx.Settings.Update(s => s.Settle(jobs));
        Redraw();
    }

    // MARK: What each device does

    private void RenderDevices(NowModel model, NetworkState state, DateTimeOffset now)
    {
        devices.Children.Clear();
        if (state.OffersSetup)
        {
            var setUp = Parts.Button(T[TextKeys.SetUp], P, accent: true);
            setUp.HorizontalAlignment = HorizontalAlignment.Left;
            setUp.Margin = new Thickness(0, 12, 0, 0);
            setUp.Click += (_, _) => Ctx.Actions.SetUp();
            devices.Children.Add(setUp);
            return;
        }
        if (model.Devices.Count == 0)
        {
            devices.Children.Add(Empty(T.NoDevices(state)));
            return;
        }
        // The names share a column, as wide as the longest one needs.
        var width = Math.Clamp(model.Devices.Max(d => d.Device.Name.Length) * 8 + 34, 120, 240) * Ui.Scale;
        foreach (var device in model.Devices)
        {
            if (devices.Children.Count > 0) devices.Children.Add(Parts.Hairline(P));
            devices.Children.Add(Lane(device, width, state, now));
        }
    }

    private Grid Lane(NowDevice device, double width, NetworkState state, DateTimeOffset now)
    {
        var lane = Parts.Columns(Parts.Px(width), Parts.Star);
        lane.ColumnSpacing = 8;
        lane.Padding = new Thickness(0, 4, 0, 4);
        var name = Parts.Marked(new StateMark(P, Marks.Of(device.State)), Parts.Mono(device.Device.Name, 13, P.Text, FontWeights.SemiBold));
        var words = new StackPanel();
        words.Children.Add(name);
        if (T.ExtensionMark(device.Device, now) is { } until)
        {
            var note = Parts.Marked(new StateMark(P, Mark.Special), Parts.Text(until, 12, brush: P.Attention));
            note.Margin = new Thickness(0, 2, 0, 0);
            ToolTipService.SetToolTip(note, T.ExtensionNote(device.Device, now));
            words.Children.Add(note);
        }
        var open = Parts.RowButton(words, device.Device.Name, P, new Thickness(6, 7, 6, 7));
        open.Margin = new Thickness(-6, 0, 0, 0);
        open.VerticalAlignment = VerticalAlignment.Top;
        open.MinHeight = 36 * Ui.Scale;
        open.Click += (_, _) => Ctx.Actions.ShowDevice(device.Device.Name);
        lane.Children.Add(open);

        var jobs = new StackPanel().At(1);
        foreach (var job in device.Jobs) jobs.Children.Add(Running(job, device.Device.Name));
        if (device.Jobs.Count == 0)
        {
            var status = Parts.Text(T.DeviceStatus(device.Device, state, now), 13, brush: P.SecondaryText);
            status.Height = 36 * Ui.Scale;
            status.Padding = new Thickness(0, 8, 0, 0);
            jobs.Children.Add(status);
            live.Add((m, t) =>
            {
                if (m.Devices.FirstOrDefault(d => d.Device.Name == device.Device.Name) is { } current)
                    status.Text = T.DeviceStatus(current.Device, Ctx.Model.State, t);
            });
        }
        lane.Children.Add(jobs);
        return lane;
    }

    /// <summary>A running job: how far it is and when it will be done.</summary>
    private Grid Running(RunningJob running, string device)
    {
        var job = running.Job;
        var row = Parts.Columns(Parts.Star, Parts.Px(narrow ? 72 : 160), Parts.Px((narrow ? 140 : 170) * Ui.Scale));
        row.ColumnSpacing = 14;
        row.Children.Add(new NameLine(JobName(job), Project(job)));
        var bar = new JobProgress(P).At(1);
        row.Children.Add(bar);
        var time = Parts.Text("", 13, brush: P.SecondaryText).At(2);
        time.HorizontalAlignment = HorizontalAlignment.Right;
        row.Children.Add(time);
        void Show(RunningJob r, DateTimeOffset now)
        {
            bar.Show(r.Progress);
            var clock = T.RunningJobClock(r.Job, now);
            time.Text = r.Overrun ? T[TextKeys.LongerThanExpected] : T.DoneBy(r, now, withDelay: !narrow) ?? clock;
            time.Foreground = r.Overrun ? P.Attention : P.SecondaryText;
            Tip(time, T.RunningNote(r.Job, now));
        }
        Show(running, DateTimeOffset.Now);
        live.Add((m, now) =>
        {
            if (m.Devices.SelectMany(d => d.Jobs).FirstOrDefault(r => r.Job.Id == job.Id) is { } current) Show(current, now);
        });
        return Row(job, row, Texts.JobName(job) + ", " + device, null, menu => menu.Items.Add(CancelItem(job)));
    }

    // MARK: What waits

    private void RenderQueue(NowModel model, NetworkState state, DateTimeOffset now)
    {
        queue.Children.Clear();
        queueCount.Text = model.Queue.Count > 0 ? model.Queue.Count.ToString("N0", T.Culture) : "";
        // Without the hub nobody knows what waits; the title says so already.
        var known = state.Connection == ConnectionState.Connected && state.HubReachable;
        queueSection.Visibility = known || model.Queue.Count > 0 ? Visibility.Visible : Visibility.Collapsed;
        if (model.Queue.Count == 0)
        {
            queue.Children.Add(Empty(T[TextKeys.QueueEmpty]));
            return;
        }
        var rows = allQueued ? model.Queue : model.Queue.Take(QueueShown).ToList();
        if (model.Queue.Count < GroupFrom)
        {
            foreach (var waiting in rows) AddWaiting(waiting, withProject: true);
        }
        else
        {
            foreach (var project in rows.GroupBy(q => q.Job.Spec.Project))
            {
                var count = model.Queue.Count(q => q.Job.Spec.Project == project.Key);
                var title = Parts.Stack(8, Orientation.Horizontal, Parts.Mono(project.Key, 13, P.Text, FontWeights.SemiBold),
                    Parts.Text(count.ToString("N0", T.Culture), 13, brush: P.SecondaryText));
                title.Margin = new Thickness(0, 12, 0, 6);
                queue.Children.Add(title);
                foreach (var waiting in project) AddWaiting(waiting, withProject: false);
            }
        }
        if (model.Queue.Count <= QueueShown) return;
        var more = Parts.Button(allQueued ? T[TextKeys.QueueShowLess]
            : string.Format(T.Culture, T[TextKeys.QueueShowMore], model.Queue.Count - QueueShown), P, quiet: true);
        more.HorizontalAlignment = HorizontalAlignment.Left;
        more.Margin = new Thickness(-13, 4, 0, 0);
        more.Click += (_, _) =>
        {
            allQueued = !allQueued;
            Redraw();
        };
        queue.Children.Add(more);
    }

    private void AddWaiting(QueuedJob waiting, bool withProject)
    {
        if (queue.Children.LastOrDefault() is Grid) queue.Children.Add(Parts.Hairline(P));
        queue.Children.Add(Waiting(waiting, withProject));
    }

    private Grid Waiting(QueuedJob waiting, bool withProject)
    {
        var id = waiting.Job.Id;
        var row = Parts.Columns(Parts.Px(22 * Ui.Scale), Parts.Stars(2), Parts.Stars(3), Parts.Auto);
        row.ColumnSpacing = 12;
        var number = Parts.Text("", 13, brush: P.SecondaryText);
        row.Children.Add(number);
        row.Children.Add(new NameLine(JobName(waiting.Job), withProject ? Project(waiting.Job) : null).At(1));

        var note = T.PlacementNote(waiting.Job);
        var refusal = refused.GetValueOrDefault(id);
        var reason = Parts.Text("", 13, brush: refusal is not null ? P.Failure : waiting.Stuck ? P.Attention : P.SecondaryText);
        FrameworkElement why = reason;
        TextBlock? hand = null;
        var placedBy = waiting.Job.Placement?.By is { } by ? string.Format(T.Culture, T[TextKeys.PlacedBy], by) : null;
        if (note is not null)
        {
            hand = Parts.Text(note, 13, brush: P.Attention);
            // With little room what a person decided goes first; the reason is then in its tooltip.
            why = narrow && refusal is null ? Parts.Marked(new StateMark(P, Mark.Special), hand)
                : new NameLine(Parts.Stack(7, Orientation.Horizontal, new StateMark(P, Mark.Special), hand), reason, 10);
        }
        else if (waiting.Stuck && refusal is null)
        {
            why = Parts.Marked(new StateMark(P, Mark.Special), reason);
        }
        row.Children.Add(why.At(2));
        var finish = Parts.Text("", 13, brush: P.SecondaryText).At(3);
        finish.Visibility = narrow ? Visibility.Collapsed : Visibility.Visible;
        row.Children.Add(finish);
        live.Add((m, now) =>
        {
            if (m.Queue.FirstOrDefault(q => q.Job.Id == id) is not { } current) return;
            number.Text = current.Number.ToString(T.Culture);
            reason.Text = refusal ?? T.QueueReason(current);
            if (hand is not null && (narrow ? string.Join("\n", new[] { placedBy, reason.Text }.OfType<string>()) : placedBy) is { } about) Tip(hand, about);
            finish.Text = T.DoneBy(current.Finish, now) ?? "";
            Tip(finish, T.JobEstimates(current.Job));
        });

        var assign = Parts.Button(T[TextKeys.Assign], P);
        assign.Click += (_, _) => Assign(assign, id);
        return Row(waiting.Job, row, Texts.JobName(waiting.Job), assign, menu =>
        {
            var placement = Ctx.Model.State.JobById(id)?.Placement ?? Placement.None;
            menu.Items.Add(Item(placement.First ? TextKeys.PlaceNotFirst : TextKeys.PlaceFirst, () => Place(id, placement with { First = !placement.First })));
            if (placement.Device is not null || placement.First) menu.Items.Add(Item(TextKeys.PlaceAutomatic, () => Place(id, Placement.None)));
            menu.Items.Add(new MenuFlyoutSeparator());
            menu.Items.Add(CancelItem(waiting.Job));
        });
    }

    /// <summary>The panel to choose a device, hanging on the button of the row.</summary>
    private void Assign(FrameworkElement at, string id)
    {
        if (Ctx.Model.State.JobById(id) is not { State: JobState.Queued } job) return;
        refused.Remove(id);
        var flyout = new Flyout { Placement = FlyoutPlacementMode.BottomEdgeAlignedRight };
        flyout.Content = new AssignPanel(Ctx, job, flyout.Hide, placement => TryPlace(id, placement));
        flyout.FlyoutPresenterStyle = PanelStyle.For(P);
        Hold(flyout);
        flyout.ShowAt(at);
    }

    /// <summary>Asks the hub; the answer is null, or why it refused.</summary>
    private async Task<string?> TryPlace(string id, Placement placement)
    {
        string? problem = null;
        try
        {
            await Ctx.Data.Api.PlaceAsync(id, placement);
        }
        catch (BackendException e)
        {
            problem = string.Format(T.Culture, T[TextKeys.AssignRefused], T.LoadProblem(e));
        }
        await Ctx.Model.RefreshAsync();
        return problem;
    }

    private async void Place(string id, Placement placement)
    {
        refused.Remove(id);
        if (await TryPlace(id, placement) is { } problem) refused[id] = problem;
        Redraw();
    }

    // MARK: The day

    private void RenderTimeline(NetworkState state, DateTimeOffset now)
    {
        // The running bars and the line for now move slowly; redraw them twice a minute.
        var key = string.Join(",", state.Jobs.Select(j => j.Id + j.State + j.Device)) + "|" + string.Join(",", state.SortedDevices.Select(d => d.Name)) + "|" + problem;
        if (key == shownTimeline && now - drawnTimeline < TimelineEvery) return;
        (shownTimeline, drawnTimeline) = (key, now);
        timeline.Children.Clear();
        var (from, to) = Zones.Day(now, Ctx.Data.Zone);
        var model = Timeline.Build(Now.Merged(earlier, state.Jobs), state.SortedDevices, from, to, now, Ctx.Data.Zone);
        if (problem is not null && state.HubReachable) timeline.Children.Add(Failure(problem));
        else if (model.Rows.Count > 0) timeline.Children.Add(new TimelineChart(model, P, T, log.Show));
        else timeline.Children.Add(Parts.Text(T[TextKeys.RecentNone], 13, brush: P.SecondaryText));
    }

    // MARK: Pieces

    private TextBlock JobName(Job job) => Parts.Mono(Texts.JobTitle(job), 13, P.Text, FontWeights.SemiBold);

    private TextBlock? Project(Job job) => job.Spec.Project.Length > 0 ? Parts.Mono(job.Spec.Project, 13, P.SecondaryText) : null;

    private TextBlock Empty(string text)
    {
        var line = Parts.Wrapping(text, 13, P.SecondaryText);
        line.Margin = new Thickness(0, 12, 0, 0);
        return line;
    }

    /// <summary>A job's row: a click on it opens the log; its buttons and a menu stand at the end.</summary>
    private Grid Row(Job job, FrameworkElement content, string name, Button? action, Action<MenuFlyout> fill)
    {
        var open = Parts.RowButton(content, name, P, new Thickness(6, 0, 6, 0));
        open.Margin = new Thickness(-6, 0, 0, 0);
        open.Height = 36 * Ui.Scale;
        open.Click += (_, _) => log.Show(Ctx.Model.State.JobById(job.Id) ?? job);
        ToolTipService.SetToolTip(open, T[TextKeys.NowViewLog]);

        var more = Parts.IconButton(Glyphs.More, T[TextKeys.AssignMore], P);
        more.Click += (_, _) =>
        {
            var menu = new MenuFlyout { Placement = FlyoutPlacementMode.BottomEdgeAlignedRight };
            menu.Items.Add(Item(TextKeys.NowViewLog, () => log.Show(Ctx.Model.State.JobById(job.Id) ?? job)));
            fill(menu);
            Hold(menu);
            menu.ShowAt(more);
        };
        var row = Parts.Columns(Parts.Star, Parts.Auto, Parts.Auto);
        row.ColumnSpacing = 4;
        row.Padding = new Thickness(0, 2, 0, 2);
        row.Children.Add(open);
        if (action is not null) row.Children.Add(action.At(1));
        row.Children.Add(more.At(2));
        return row;
    }

    private MenuFlyoutItem Item(string key, Action action)
    {
        var item = new MenuFlyoutItem { Text = T[key] };
        item.Click += (_, _) => action();
        return item;
    }

    private MenuFlyoutItem CancelItem(Job job) => Item(TextKeys.CancelJob, () => Cancel(job));

    /// <summary>Keeps the rows as they are until the menu or panel closes, then catches up.</summary>
    private void Hold(FlyoutBase flyout)
    {
        held++;
        flyout.Closed += (_, _) =>
        {
            held--;
            Render(Ctx.Model.State, DateTimeOffset.Now);
        };
    }

    private static void Tip(FrameworkElement element, string? tip)
    {
        if (ToolTipService.GetToolTip(element) as string != tip) ToolTipService.SetToolTip(element, tip);
    }
}
