using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Controls.Primitives;
using PCN.Core.Display;
using PCN.Core.Models;
using PCN.Core.State;

namespace PCN.Tray.Views;

/// <summary>
/// One device: what it does and until when it computes, its load over time, what jobs may use,
/// what slows them there, and its last jobs.
/// </summary>
internal sealed class DeviceScreen : Screen
{
    private const int MostJobs = 6;
    private static readonly TimeSpan ReloadAfter = TimeSpan.FromMinutes(1);

    /// <summary>How far back the curves go; the same for every device the user opens.</summary>
    private static DeviceSpan chosen = DeviceSpan.Day;

    private readonly string name;
    private readonly StateMark mark;
    private readonly TextBlock status;
    private readonly StackPanel actions = new() { Orientation = Orientation.Horizontal, Spacing = 8 };
    private readonly Border exception;
    private readonly FigureRow figures;
    private readonly StackPanel curves = new() { Spacing = 24, Margin = new Thickness(0, 12, 0, 0) };
    private readonly Grid facts = Parts.Columns(Parts.Star, Parts.Star);
    private readonly StackPanel slows = new() { Spacing = 8, Margin = new Thickness(0, 12, 0, 0) };
    private readonly StackPanel slowsSection;
    private readonly StackPanel limits = new();
    private readonly StackPanel jobs = new() { Margin = new Thickness(0, 4, 0, 0) };
    private Button? extend, change;

    /// <summary>An answer with the span it is for: while the next one loads, the page keeps showing this one.</summary>
    private (DeviceSpan Span, DeviceMeasurements Measured)? loaded;
    private DateTimeOffset loadedAt;
    private string? offered, shownFigures, shownLimits, shownException;

    public DeviceScreen(ViewContext ctx, string name) : base(ctx, name)
    {
        this.name = name;
        Title.FontFamily = Ui.Mono;
        mark = new StateMark(P, Mark.Away);
        status = Parts.Wrapping("", 13, P.SecondaryText);
        var note = Parts.Marked(mark, status);
        note.Margin = new Thickness(0, 6, 0, 0);
        AddToTitle(note);
        AddToHeader(actions);

        var span = new Segmented(P, T[TextKeys.DeviceLoad], Enum.GetValues<DeviceSpan>().Select(T.SpanName).ToArray());
        span.Select((int)chosen, raise: false);
        span.SelectionChanged += (_, index) =>
        {
            chosen = (DeviceSpan)index;
            Reload();
        };

        exception = Parts.Card(P, padding: new Thickness(16, 6, 6, 6));
        exception.Visibility = Visibility.Collapsed;
        figures = new FigureRow(P);
        slowsSection = Parts.Section(T[TextKeys.DeviceSlows], P, slows).At(1);
        facts.ColumnSpacing = 40;
        facts.Children.Add(Parts.Section(T[TextKeys.DeviceLimits], P, limits));
        facts.Children.Add(slowsSection);
        ShowSlows(null);

        var all = Parts.Button(T[TextKeys.DeviceAllJobs], P, quiet: true);
        all.Click += (_, _) => Ctx.Actions.ShowHistory(new HistoryFilter(null, name, null, HistoryRange.Week));
        // Its words, not its empty surface, end where the rows end.
        all.Margin = new Thickness(0, 0, -13, 0);
        Body = Parts.Stack(28, Orientation.Vertical, exception, figures, Parts.Section(T[TextKeys.DeviceLoad], P, curves, span),
            facts, Parts.Section(T[TextKeys.DeviceRecentJobs], P, jobs, all));
    }

    private Device? Device => Ctx.Model.State.Devices.FirstOrDefault(d => d.Name == name);

    public override void Reload()
    {
        loadedAt = DateTimeOffset.Now;
        var wanted = chosen;
        Load(() => Ctx.Data.MeasurementsAsync(name, wanted),
            measured =>
            {
                loaded = (wanted, measured);
                ShowCurves();
            },
            message =>
            {
                loaded = null;
                ShowProblem(Failure(message));
            },
            kind: "curves",
            // Asking again changes nothing: the agent on this PC does not know the route yet.
            unavailable: () =>
            {
                loaded = null;
                ShowProblem(Parts.Wrapping(T[TextKeys.DeviceAgentTooOld], 13, P.SecondaryText));
            });
        // The curves already tell when the hub is away; the last jobs then stay as they were.
        Load(() => Ctx.Data.JobsAsync(new JobQuery { Device = name, Limit = MostJobs }), page => ShowJobs(page, DateTimeOffset.Now), _ => { }, kind: "jobs");
    }

    public override void Tick(DateTimeOffset now)
    {
        if (now - loadedAt >= ReloadAfter) Reload();
        else Render(Ctx.Model.State, now);
    }

    public override void Render(NetworkState state, DateTimeOffset now)
    {
        if (Device is not { } device) return;
        mark.Show(Marks.Of(Sidebar.Show(device)));
        status.Text = T.DeviceStatusWithRoom(device, state, now);
        ShowActions(device, now);
        ShowException(device, now);

        var values = T.DeviceFigures(device);
        var key = string.Join("|", values);
        if (key != shownFigures)
        {
            shownFigures = key;
            figures.Show(values.Select(f => new Figure(f.Title, f.Value, f.Detail)));
            // Hidden, the row takes no gap either.
            figures.Visibility = values.Count > 0 ? Visibility.Visible : Visibility.Collapsed;
        }
        var rows = T.DeviceLimits(device);
        key = string.Join("|", rows);
        if (key == shownLimits) return;
        shownLimits = key;
        limits.Children.Clear();
        foreach (var (title, value) in rows)
        {
            if (limits.Children.Count > 0) limits.Children.Add(Parts.Hairline(P));
            var row = Parts.Columns(Parts.Auto, Parts.Star);
            row.ColumnSpacing = 16;
            row.Height = 32 * Ui.Scale;
            row.Children.Add(Parts.Text(title, 13, brush: P.SecondaryText));
            var end = Parts.Text(value, 13, brush: P.Text).At(1);
            end.HorizontalAlignment = HorizontalAlignment.Right;
            row.Children.Add(end);
            limits.Children.Add(row);
        }
    }

    /// <summary>Wake, pause or resume, and computing on until a time; made again only when something else is on offer, so an open menu stays.</summary>
    private void ShowActions(Device device, DateTimeOffset now)
    {
        var offers = DeviceMenu.Key(device, now);
        if (offers == offered) return;
        offered = offers;
        extend = null;
        actions.Children.Clear();
        if (!device.Online && device.Wakeable)
        {
            var wake = Parts.Button(T[TextKeys.WakeDevice], P, glyph: Glyphs.Refresh);
            wake.Click += (_, _) => Ctx.Actions.Wake(name);
            actions.Children.Add(wake);
        }
        if (!device.RunsJobs) return;
        if (device.ExtensionAt(now) is null)
        {
            extend = Parts.Button(T[TextKeys.Extend], P, glyph: Glyphs.Clock);
            extend.Click += (sender, _) => OpenExtend((FrameworkElement)sender);
            actions.Children.Add(extend);
        }
        if (device.Paused.IsPaused())
        {
            var resume = Parts.Button(T[TextKeys.ResumeDevice], P, accent: true, glyph: Glyphs.Play);
            resume.Click += (_, _) => Ctx.Actions.PauseDevice(name, PauseMode.Off);
            actions.Children.Add(resume);
            return;
        }
        var pause = Parts.Button(T[TextKeys.PauseDevice], P, glyph: Glyphs.Pause);
        var menu = new MenuFlyout { Placement = FlyoutPlacementMode.BottomEdgeAlignedRight };
        foreach (var choice in DeviceMenu.PauseChoices(Ctx, device, now)) menu.Items.Add(choice);
        pause.Flyout = menu;
        actions.Children.Add(pause);
    }

    /// <summary>Until when the device computes whatever pauses it, with the ways to change or end that.</summary>
    private void ShowException(Device device, DateTimeOffset now)
    {
        var note = T.ExtensionNote(device, now);
        if (note == shownException) return;
        shownException = note;
        exception.Visibility = note is null ? Visibility.Collapsed : Visibility.Visible;
        if (note is null) return;
        var row = Parts.Columns(Parts.Star, Parts.Auto, Parts.Auto);
        row.ColumnSpacing = 8;
        var words = Parts.Stack(1, Orientation.Vertical, Parts.Text(note, 13, brush: P.Text), Parts.Wrapping(T.ExtendEffect(device, now), 12, P.SecondaryText));
        words.Margin = new Thickness(0, 6, 0, 6);
        var marked = Parts.Columns(Parts.Auto, Parts.Star);
        marked.ColumnSpacing = 10;
        marked.Children.Add(new StateMark(P, Mark.Special));
        marked.Children.Add(words.At(1));
        row.Children.Add(marked);
        change = Parts.Button(T[TextKeys.ExtendedChange], P).At(1);
        change.Click += (sender, _) => OpenExtend((FrameworkElement)sender);
        row.Children.Add(change);
        var end = Parts.Button(T[TextKeys.ExtendedEnd], P, quiet: true).At(2);
        end.Click += (_, _) => Ctx.Actions.Extend(name, null);
        row.Children.Add(end);
        exception.Child = row;
    }

    /// <summary>Opens the question until when, also right after the page was opened from a menu.</summary>
    public void AskExtend()
    {
        if ((exception.Visibility == Visibility.Visible ? change : extend) is not { } at) return;
        if (at.IsLoaded)
        {
            OpenExtend(at);
            return;
        }
        void Once(object sender, RoutedEventArgs e)
        {
            at.Loaded -= Once;
            OpenExtend(at);
        }
        at.Loaded += Once;
    }

    private void OpenExtend(FrameworkElement at)
    {
        if (Device is not { } device) return;
        var flyout = new Flyout { Placement = FlyoutPlacementMode.BottomEdgeAlignedRight, FlyoutPresenterStyle = PanelStyle.For(P) };
        flyout.Content = new ExtendPanel(Ctx, device, flyout.Hide);
        flyout.ShowAt(at);
    }

    private void ShowProblem(FrameworkElement problem)
    {
        curves.Children.Clear();
        curves.Children.Add(problem);
        ShowSlows(null);
    }

    private void ShowCurves()
    {
        if (loaded is not { } answer || Device is not { } device) return;
        var model = DevicePage.Curves(answer.Measured, device, answer.Span, DateTimeOffset.Now, Ctx.Data.Zone);
        curves.Children.Clear();
        curves.Children.Add(CurveOf(null, model, model.Load, 0, new double[] { 0, 50, 100 }, "_percent"));
        if (model.Heat.Count > 0)
        {
            // Up to 80 °C, and further only when it got hotter.
            var steps = Math.Max(4, (int)Math.Ceiling((model.Heat.SelectMany(l => l.Points).Max() ?? 0) / 20));
            curves.Children.Add(CurveOf(T[TextKeys.DeviceTemperature], model, model.Heat, 20, Enumerable.Range(1, steps).Select(i => i * 20.0).ToList(), "_temp"));
        }
        ShowSlows(answer.Measured);
    }

    private StackPanel CurveOf(string? title, DeviceCurves model, IReadOnlyList<Curve> lines, double low, IReadOnlyList<double> marks, string unit)
    {
        var header = Parts.Columns(Parts.Auto, Parts.Auto, Parts.Star);
        header.ColumnSpacing = 14;
        if (title is not null) header.Children.Add(Parts.Text(title, 13, brush: P.Text));
        header.Children.Add(CurvesChart.Legend(lines, P, T).At(1));
        // The values under the pointer, beside the names so that nothing covers the lines.
        var tip = Parts.Text("", 12, brush: P.Text).At(2);
        tip.HorizontalAlignment = HorizontalAlignment.Right;
        header.Children.Add(tip);
        UIElement content = lines.Count == 0
            ? Parts.Text(T[TextKeys.DeviceNoHistory], 13, brush: P.SecondaryText)
            : new CurvesChart(model, lines, low, marks, P, T, unit, text => tip.Text = text ?? "");
        return Parts.Stack(12, Orientation.Vertical, header, content);
    }

    /// <summary>What slows jobs shows only once something was measured.</summary>
    private void ShowSlows(DeviceMeasurements? measured)
    {
        slows.Children.Clear();
        var lines = measured is { Runs: > 0 } && Device is { } device ? T.DeviceSlows(device, measured) : [];
        foreach (var line in lines) slows.Children.Add(Parts.Wrapping(line, 13, P.Text));
        slowsSection.Visibility = lines.Count > 0 ? Visibility.Visible : Visibility.Collapsed;
    }

    private void ShowJobs(IReadOnlyList<Job> list, DateTimeOffset now)
    {
        jobs.Children.Clear();
        if (list.Count == 0) jobs.Children.Add(Parts.Text(T[TextKeys.KpiNoJobs], 13, brush: P.SecondaryText));
        foreach (var (job, _, duration) in HistoryPage.Rows(list, now))
        {
            var ended = job.Finished is { } at ? T.FinishedAt(at, now) : T.StateName(job.State);
            jobs.Children.Add(CompactRow(job, job.Spec.Project, duration is { } d ? T.Length(d) + Texts.Separator + ended : ended));
        }
    }
}
