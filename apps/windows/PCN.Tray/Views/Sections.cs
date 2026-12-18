using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using PCN.Core.Display;
using PCN.Core.Models;
using PCN.Core.State;

namespace PCN.Tray.Views;

/// <summary>The state of this PC in one line, with a sentence below it.</summary>
internal sealed class HeaderView : Grid
{
    private readonly Palette palette;
    private readonly Border mark;
    private readonly TextBlock title;
    private readonly TextBlock subtitle;
    private TrayState? shownState;

    public HeaderView(Palette palette)
    {
        this.palette = palette;
        Padding = new Thickness(Metrics.Inset, 16, Metrics.Inset, 10);
        ColumnSpacing = 12;
        ColumnDefinitions.Add(new ColumnDefinition { Width = Parts.Auto });
        ColumnDefinitions.Add(new ColumnDefinition { Width = Parts.Star });

        mark = new Border
        {
            Width = 40,
            Height = 40,
            CornerRadius = new CornerRadius(20),
            Background = palette.SubtleFill,
            VerticalAlignment = VerticalAlignment.Top,
        }.At(0);
        title = Parts.Text("", 16, FontWeights.SemiBold);
        subtitle = Parts.Wrapping("", 12, palette.SecondaryText);
        subtitle.MaxLines = 3;
        subtitle.TextTrimming = TextTrimming.CharacterEllipsis;
        var text = new StackPanel { VerticalAlignment = VerticalAlignment.Center, Spacing = 2 }.At(1);
        text.Children.Add(title);
        text.Children.Add(subtitle);

        Children.Add(mark);
        Children.Add(text);
    }

    public void Update(NetworkState state, Texts texts)
    {
        var trayState = state.Connection == ConnectionState.Starting ? TrayState.Idle : state.TrayState;
        if (shownState != trayState)
        {
            mark.Child = StateMark.Create(trayState, palette, 22);
            shownState = trayState;
        }
        title.Text = texts.HeaderTitle(state);
        subtitle.Text = texts.HeaderSubtitle(state);
    }
}

/// <summary>Every device of the network: this PC first, then the others by name.</summary>
internal sealed class DevicesView : StackPanel
{
    private readonly Palette palette;
    private readonly SectionHeader header;
    private readonly TextBlock empty;
    private readonly StackPanel rows = new();
    private readonly Dictionary<string, ListRow> byName = [];

    public DevicesView(Palette palette, Texts texts)
    {
        this.palette = palette;
        header = Parts.Header(texts[TextKeys.Devices], palette);
        empty = Parts.Text(texts[TextKeys.NoDevices], 12, brush: palette.SecondaryText);
        empty.Margin = new Thickness(Metrics.Inset, 2, Metrics.Inset, 4);
        Children.Add(header);
        Children.Add(empty);
        Children.Add(rows);
    }

    public void Update(NetworkState state, Texts texts, DateTimeOffset now)
    {
        var devices = state.SortedDevices;
        header.Detail = devices.Count == 0 ? "" : texts.DevicesSummary(devices);
        empty.Visibility = devices.Count == 0 ? Visibility.Visible : Visibility.Collapsed;

        var thisPc = texts[TextKeys.ThisPc];
        Reconcile(rows, byName, devices.Select(d => d.Name).ToList(), () => new ListRow(palette));
        foreach (var device in devices)
        {
            var row = byName[device.Name];
            var activity = DeviceActivities.Of(device);
            row.SetIcon(DeviceGlyph(device), dimmed: !device.Online);
            row.SetTitle(device.Name, device.Name == state.ThisDeviceName ? thisPc : null);
            row.SetDetail(texts.DeviceStatus(device, state, now), palette.For(activity));
            if (device.Online)
            {
                row.SetTrailing(null, texts.Percent(device.Load.CpuPercent));
                row.SetLoad(device.Load.CpuPercent, palette.For(activity == DeviceActivity.Computing ? DeviceActivity.Computing : DeviceActivity.Idle));
                AutomationName(row, $"{device.Name}, {texts.CpuLabel(device)}");
            }
            else
            {
                row.SetTrailing(null, null);
                row.SetLoad(null);
                AutomationName(row, device.Name);
            }
        }
    }

    private static string DeviceGlyph(Device device)
    {
        if (device.IsVps) return Glyphs.Cloud;
        return device.Os == "darwin" ? Glyphs.Laptop : Glyphs.Desktop;
    }

    private static void AutomationName(FrameworkElement element, string name) =>
        Microsoft.UI.Xaml.Automation.AutomationProperties.SetName(element, name);

    /// <summary>Keeps one row per key, in the given order, reusing rows so nothing flickers.</summary>
    internal static void Reconcile<TRow>(Panel panel, Dictionary<string, TRow> byKey, IReadOnlyList<string> keys, Func<TRow> create)
        where TRow : UIElement
    {
        foreach (var gone in byKey.Keys.Except(keys).ToList())
        {
            panel.Children.Remove(byKey[gone]);
            byKey.Remove(gone);
        }
        for (var i = 0; i < keys.Count; i++)
        {
            if (!byKey.TryGetValue(keys[i], out var row))
            {
                row = create();
                byKey[keys[i]] = row;
            }
            var at = panel.Children.IndexOf(row);
            if (at == i) continue;
            if (at >= 0) panel.Children.RemoveAt(at);
            panel.Children.Insert(i, row);
        }
    }
}

/// <summary>Running jobs with their elapsed time, then the queue; each with when it would be done on the other devices.</summary>
internal sealed class JobsView : StackPanel
{
    /// <summary>Long lists would make the window grow past the screen; the rest is summarised.</summary>
    private const int VisibleRows = 4;

    private readonly Palette palette;
    private readonly SectionHeader jobsHeader;
    private readonly TextBlock nothing;
    private readonly SectionHeader runningHeader;
    private readonly StackPanel runningRows = new();
    private readonly TextBlock runningMore;
    private readonly SectionHeader queueHeader;
    private readonly StackPanel queueRows = new();
    private readonly TextBlock queueMore;
    private readonly Dictionary<string, ListRow> running = [];
    private readonly Dictionary<string, ListRow> queued = [];

    public JobsView(Palette palette, Texts texts)
    {
        this.palette = palette;
        jobsHeader = Parts.Header(texts[TextKeys.Jobs], palette);
        nothing = Parts.Text(texts[TextKeys.NothingRunning], 12, brush: palette.SecondaryText);
        nothing.Margin = new Thickness(Metrics.Inset, 2, Metrics.Inset, 4);
        runningHeader = Parts.Header(texts[TextKeys.Running], palette);
        runningMore = More(palette);
        queueHeader = Parts.Header(texts[TextKeys.Queue], palette);
        queueMore = More(palette);

        foreach (var child in new UIElement[] { jobsHeader, nothing, runningHeader, runningRows, runningMore, queueHeader, queueRows, queueMore })
            Children.Add(child);
    }

    private static TextBlock More(Palette palette)
    {
        var more = Parts.Text("", 12, brush: palette.TertiaryText);
        more.Margin = new Thickness(Metrics.Inset + Metrics.IconSize + 12, 0, Metrics.Inset, 4);
        return more;
    }

    public void Update(NetworkState state, Texts texts, DateTimeOffset now)
    {
        var active = state.RunningJobs;
        var waiting = state.QueuedJobs;
        var none = active.Count == 0 && waiting.Count == 0;
        Show(jobsHeader, none);
        Show(nothing, none);

        Show(runningHeader, active.Count > 0);
        runningHeader.Detail = active.Count.ToString(texts.Culture);
        var shownRunning = active.Take(VisibleRows).ToList();
        DevicesView.Reconcile(runningRows, running, shownRunning.Select(j => j.Id).ToList(), () => new ListRow(palette));
        foreach (var job in shownRunning)
        {
            var row = running[job.Id];
            row.SetIcon(Glyphs.ForJobKind(job.Spec.Kind), palette.Computing);
            row.SetTitle(Texts.JobTitle(job));
            row.SetDetail(texts.RunningJobLocation(job));
            row.SetTrailing(texts.RunningJobClock(job, now), texts.RunningJobDetail(job, now));
            row.SetLoad(null);
            row.SetNote(texts.JobEstimates(job), texts.JobEstimateReasons(job));
        }
        SetMore(runningMore, active.Count - shownRunning.Count, texts);

        Show(queueHeader, waiting.Count > 0);
        queueHeader.Detail = waiting.Count.ToString(texts.Culture);
        var shownQueued = waiting.Take(VisibleRows).ToList();
        DevicesView.Reconcile(queueRows, queued, shownQueued.Select(j => j.Id).ToList(), () => new ListRow(palette));
        foreach (var job in shownQueued)
        {
            var row = queued[job.Id];
            row.SetIcon(Glyphs.ForJobKind(job.Spec.Kind));
            row.SetTitle(Texts.JobTitle(job));
            row.SetDetail(texts.QueuedJobDetail(job));
            row.SetTrailing(null, texts.QueuedJobWait(job, now));
            row.SetLoad(null);
            row.SetNote(texts.JobEstimates(job), texts.JobEstimateReasons(job));
        }
        SetMore(queueMore, waiting.Count - shownQueued.Count, texts);
    }

    private static void SetMore(TextBlock more, int hidden, Texts texts)
    {
        more.Visibility = hidden > 0 ? Visibility.Visible : Visibility.Collapsed;
        if (hidden > 0) more.Text = texts.MoreRows(hidden);
    }

    private static void Show(UIElement element, bool visible) =>
        element.Visibility = visible ? Visibility.Visible : Visibility.Collapsed;
}
