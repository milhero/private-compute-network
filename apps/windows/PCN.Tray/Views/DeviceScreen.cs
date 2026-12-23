using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Controls.Primitives;
using PCN.Core.Display;
using PCN.Core.LocalApi;
using PCN.Core.Models;
using PCN.Core.State;

namespace PCN.Tray.Views;

/// <summary>
/// One device: what it is doing, its load over time, what slows jobs on it, what jobs may use,
/// and its last jobs.
/// </summary>
internal sealed class DeviceScreen : Screen
{
    private const int MostJobs = 6;
    private static readonly TimeSpan ReloadAfter = TimeSpan.FromMinutes(1);

    /// <summary>How far back the curves go; the same for every device the user opens.</summary>
    private static DeviceSpan chosen = DeviceSpan.Day;

    private readonly string name;
    private readonly Microsoft.UI.Xaml.Shapes.Ellipse dot;
    private readonly TextBlock status;
    private readonly StackPanel actions = new() { Orientation = Orientation.Horizontal, Spacing = 8 };
    private readonly FigureCards figures;
    private readonly StackPanel curves = new() { Spacing = Ui.Gap };
    private readonly StackPanel slows = new() { Spacing = 10 };
    private readonly StackPanel limits = new() { Spacing = 10 };
    private readonly StackPanel jobs = new() { Spacing = 2 };

    /// <summary>An answer with the span it is for: while the next one loads, the page keeps showing this one.</summary>
    private (DeviceSpan Span, DeviceMeasurements Measured)? loaded;
    private DateTimeOffset loadedAt;
    private (bool, bool, bool)? offered;
    private string? shownFigures, shownLimits;

    public DeviceScreen(ViewContext ctx, string name) : base(ctx, name)
    {
        this.name = name;
        dot = Parts.Dot(P.Paused);
        status = Parts.Text("", 13, brush: P.SecondaryText);
        var note = Parts.Dotted(null, status);
        note.ColumnSpacing = 7;
        note.Children.Add(dot);
        note.Margin = new Thickness(0, 6, 0, 0);
        AddToTitle(note);

        var span = new Segmented(P, T[TextKeys.DeviceLoad], Enum.GetValues<DeviceSpan>().Select(T.SpanName).ToArray());
        span.Select((int)chosen, raise: false);
        span.SelectionChanged += (_, index) =>
        {
            chosen = (DeviceSpan)index;
            Reload();
        };
        AddToHeader(actions);
        AddToHeader(span);

        figures = new FigureCards(P);
        var columns = Parts.Columns(Parts.Star, Parts.Star);
        columns.ColumnSpacing = Ui.Gap;
        columns.Children.Add(Parts.Card(P, slows).At(0));
        columns.Children.Add(Parts.Card(P, limits).At(1));
        Body = Parts.Stack(Ui.Gap, Orientation.Vertical, figures, curves, columns, Parts.Card(P, jobs));
        ShowSlows(null);
        ShowJobs(null, DateTimeOffset.Now);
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
                ShowProblem(Parts.Wrapping(T[TextKeys.DeviceAgentTooOld], 12.5, P.TertiaryText));
            });
        // The curves already tell when the hub is away; the last jobs then stay as they were.
        Load(() => Ctx.Data.JobsAsync(new JobQuery { Device = name, Limit = MostJobs }), page => ShowJobs(page, DateTimeOffset.Now), _ => { }, kind: "jobs");
    }

    public override void Tick(DateTimeOffset now)
    {
        if (now - loadedAt >= ReloadAfter) Reload();
    }

    public override void Render(NetworkState state, DateTimeOffset now)
    {
        if (Device is not { } device) return;
        dot.Fill = P.For(Sidebar.Show(device));
        status.Text = T.DeviceStatus(device, state, now);
        ShowActions(device);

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
        limits.Children.Add(Heading(TextKeys.DeviceLimits));
        foreach (var (title, value) in rows)
        {
            var row = Parts.Columns(Parts.Auto, Parts.Star);
            row.ColumnSpacing = 16;
            row.Children.Add(Parts.Text(title, 12.5, brush: P.SecondaryText));
            var end = Parts.Text(value, 12.5, brush: P.Text).At(1);
            end.HorizontalAlignment = HorizontalAlignment.Right;
            row.Children.Add(end);
            limits.Children.Add(row);
        }
    }

    private TextBlock Heading(string key) => Parts.Text(T[key], 13, FontWeights.Medium, P.SecondaryText);

    /// <summary>Pause, resume or wake; made again only when something else is on offer, so an open menu stays.</summary>
    private void ShowActions(Device device)
    {
        var offers = (!device.Online && device.Wakeable, device.RunsJobs, device.Paused.IsPaused());
        if (offers == offered) return;
        offered = offers;
        actions.Children.Clear();
        if (offers.Item1)
        {
            var wake = Parts.Button(T[TextKeys.WakeDevice], P, glyph: Glyphs.Refresh);
            wake.Click += (_, _) => Ctx.Actions.Wake(name);
            actions.Children.Add(wake);
        }
        if (!device.RunsJobs) return;
        if (device.Paused.IsPaused())
        {
            var resume = Parts.Button(T[TextKeys.ResumeDevice], P, glyph: Glyphs.Play);
            resume.Click += (_, _) => Ctx.Actions.PauseDevice(name, PauseMode.Off);
            actions.Children.Add(resume);
            return;
        }
        var pause = Parts.Button(T[TextKeys.PauseDevice], P, glyph: Glyphs.Pause);
        var menu = new MenuFlyout { Placement = FlyoutPlacementMode.BottomEdgeAlignedLeft };
        foreach (var choice in DeviceMenu.PauseChoices(Ctx, name)) menu.Items.Add(choice);
        pause.Flyout = menu;
        actions.Children.Add(pause);
    }

    private void ShowProblem(FrameworkElement problem)
    {
        curves.Children.Clear();
        curves.Children.Add(Parts.Card(P, Parts.Stack(12, Orientation.Vertical, Heading(TextKeys.DeviceLoad), problem)));
        ShowSlows(null);
    }

    private void ShowCurves()
    {
        if (loaded is not { } answer || Device is not { } device) return;
        var model = DevicePage.Curves(answer.Measured, device, answer.Span, DateTimeOffset.Now, Ctx.Data.Zone);
        curves.Children.Clear();
        curves.Children.Add(CurveCard(TextKeys.DeviceLoad, model, model.Load, 0, new double[] { 0, 50, 100 }, "_percent"));
        if (model.Heat.Count > 0)
        {
            // Up to 80 °C, and further only when it got hotter.
            var steps = Math.Max(4, (int)Math.Ceiling((model.Heat.SelectMany(l => l.Points).Max() ?? 0) / 20));
            curves.Children.Add(CurveCard(TextKeys.DeviceTemperature, model, model.Heat, 20, Enumerable.Range(1, steps).Select(i => i * 20.0).ToList(), "_temp"));
        }
        ShowSlows(answer.Measured);
    }

    private Border CurveCard(string title, DeviceCurves model, IReadOnlyList<Curve> lines, double low, IReadOnlyList<double> marks, string unit)
    {
        var header = Parts.Columns(Parts.Auto, Parts.Star, Parts.Auto);
        header.ColumnSpacing = 14;
        header.Children.Add(Heading(title));
        // The values under the pointer, beside the title so that nothing covers the lines.
        var tip = Parts.Text("", 12, brush: P.TertiaryText).At(1);
        header.Children.Add(tip);
        header.Children.Add(CurvesChart.Legend(lines, P, T).At(2));
        UIElement content = lines.Count == 0
            ? Parts.Text(T[TextKeys.DeviceNoHistory], 12.5, brush: P.TertiaryText)
            : new CurvesChart(model, lines, low, marks, P, T, unit, text => tip.Text = text ?? "");
        return Parts.Card(P, Parts.Stack(14, Orientation.Vertical, header, content));
    }

    private void ShowSlows(DeviceMeasurements? measured)
    {
        slows.Children.Clear();
        slows.Children.Add(Heading(TextKeys.DeviceSlows));
        if (measured is null || Device is not { } device)
        {
            slows.Children.Add(Parts.Text("–", 12.5, brush: P.TertiaryText));
            return;
        }
        foreach (var line in T.DeviceSlows(device, measured)) slows.Children.Add(Parts.Wrapping(line, 12.5, P.Text));
    }

    private void ShowJobs(IReadOnlyList<Job>? list, DateTimeOffset now)
    {
        jobs.Children.Clear();
        var header = Parts.Columns(Parts.Star, Parts.Auto);
        header.Margin = new Thickness(0, 0, 0, 4);
        header.Children.Add(Heading(TextKeys.DeviceRecentJobs));
        var all = Parts.Button(T[TextKeys.DeviceAllJobs], P, quiet: true).At(1);
        all.Click += (_, _) => Ctx.Actions.ShowHistory(new HistoryFilter(null, name, null, HistoryRange.Week));
        // Its words, not its empty surface, end where the rows end.
        all.Margin = new Thickness(0, 0, -13, 0);
        header.Children.Add(all);
        jobs.Children.Add(header);
        if (list is null) return;
        if (list.Count == 0) jobs.Children.Add(Parts.Text(T[TextKeys.KpiNoJobs], 12.5, brush: P.TertiaryText));
        foreach (var (job, _, duration) in HistoryPage.Rows(list, now))
        {
            var ended = job.Finished is { } at ? T.FinishedAt(at, now) : T.StateName(job.State);
            jobs.Children.Add(CompactRow(job, P.For(job.State), job.Spec.Project, duration is { } d ? T.Length(d) + Texts.Separator + ended : ended));
        }
    }
}

/// <summary>What the apps offer to do with a device, for its row in the sidebar and its page.</summary>
internal static class DeviceMenu
{
    /// <summary>Pause or resume, and for a sleeping device that can be woken, Wake up.</summary>
    public static MenuFlyout Create(ViewContext ctx, Device device)
    {
        var t = ctx.Texts;
        var menu = new MenuFlyout();
        if (!device.Online && device.Wakeable)
        {
            var wake = new MenuFlyoutItem { Text = t[TextKeys.WakeDevice], Icon = new FontIcon { Glyph = Glyphs.Refresh } };
            wake.Click += (_, _) => ctx.Actions.Wake(device.Name);
            menu.Items.Add(wake);
            if (!device.RunsJobs) return menu;
            menu.Items.Add(new MenuFlyoutSeparator());
        }
        if (!device.RunsJobs) return menu;
        if (device.Paused.IsPaused())
        {
            var resume = new MenuFlyoutItem { Text = t[TextKeys.ResumeDevice], Icon = new FontIcon { Glyph = Glyphs.Play } };
            resume.Click += (_, _) => ctx.Actions.PauseDevice(device.Name, PauseMode.Off);
            menu.Items.Add(resume);
            return menu;
        }
        var pause = new MenuFlyoutSubItem { Text = t[TextKeys.PauseDevice], Icon = new FontIcon { Glyph = Glyphs.Pause } };
        foreach (var choice in PauseChoices(ctx, device.Name)) pause.Items.Add(choice);
        menu.Items.Add(pause);
        return menu;
    }

    /// <summary>Now, or once the running job is done.</summary>
    public static IEnumerable<MenuFlyoutItem> PauseChoices(ViewContext ctx, string device)
    {
        foreach (var (key, mode) in new[] { (TextKeys.PauseNow, PauseMode.Now), (TextKeys.PauseAfterJob, PauseMode.AfterJob) })
        {
            var item = new MenuFlyoutItem { Text = ctx.Texts[key] };
            item.Click += (_, _) => ctx.Actions.PauseDevice(device, mode);
            yield return item;
        }
    }
}
