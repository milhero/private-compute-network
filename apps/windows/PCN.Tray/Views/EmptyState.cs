using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using PCN.Core.Display;
using PCN.Core.Models;
using PCN.Core.State;

namespace PCN.Tray.Views;

/// <summary>
/// The jobs page without a job: what finished last, and which devices would take the next one.
/// Without the hub it says why nothing is known instead.
/// </summary>
internal sealed class EmptyState : Grid
{
    private readonly ViewContext ctx;
    private readonly FontIcon icon;
    private readonly TextBlock title;
    private readonly TextBlock detail;
    private readonly StackPanel devices = new() { Orientation = Orientation.Horizontal, Spacing = 8, HorizontalAlignment = HorizontalAlignment.Center };
    private readonly Button history;
    private string shown = "";

    public EmptyState(ViewContext ctx)
    {
        this.ctx = ctx;
        var p = ctx.Palette;
        icon = Parts.Glyph(Glyphs.Jobs, 28, p.SecondaryText);
        title = Parts.Text("", 18, FontWeights.SemiBold, p.Text);
        title.HorizontalAlignment = HorizontalAlignment.Center;
        detail = Parts.Wrapping("", 13, p.SecondaryText);
        detail.TextAlignment = TextAlignment.Center;
        detail.MaxWidth = 460 * Ui.Scale;
        history = Parts.Button(ctx.Texts[TextKeys.OpenHistory], p, glyph: Glyphs.History);
        history.HorizontalAlignment = HorizontalAlignment.Center;
        history.Click += (_, _) => ctx.Actions.Navigate(PageKind.History);

        var badge = new Border
        {
            Width = 76,
            Height = 76,
            CornerRadius = new CornerRadius(22),
            Background = p.Card,
            Child = icon,
            HorizontalAlignment = HorizontalAlignment.Center,
            Margin = new Thickness(0, 0, 0, 20),
        };
        detail.Margin = new Thickness(0, 6, 0, 0);
        devices.Margin = new Thickness(0, 22, 0, 0);
        history.Margin = new Thickness(0, 22, 0, 0);
        var middle = Parts.Stack(0, Orientation.Vertical, badge, title, detail, devices, history);
        middle.VerticalAlignment = VerticalAlignment.Center;
        middle.HorizontalAlignment = HorizontalAlignment.Center;
        Children.Add(middle);
    }

    public void Show(NetworkState state, DateTimeOffset now)
    {
        var t = ctx.Texts;
        // "No active jobs" only when the hub could say so.
        var known = state.Connection == ConnectionState.Connected && state.HubReachable;
        icon.Glyph = known ? Glyphs.Jobs : Glyphs.Offline;
        title.Text = known ? t[TextKeys.NothingRunning] : t.HeaderTitle(state);
        detail.Text = known ? t.JobsNone(state.Jobs, now) : t.HeaderSubtitle(state);
        history.Visibility = known && state.Jobs.Count > 0 ? Visibility.Visible : Visibility.Collapsed;

        var list = known ? Sidebar.Build(state, LoadHistory.Empty, now).Devices.Where(d => d.State != DeviceShow.NotSetUp).ToList() : [];
        var key = string.Join("|", list.Select(d => d.Device.Name + d.State + Status(d.Device, state, now)));
        if (key == shown) return;
        shown = key;
        devices.Children.Clear();
        // More than a handful would not fit in a row; the sidebar has them all.
        foreach (var device in list.Take(4)) devices.Children.Add(Chip(device, state, now));
    }

    private string Status(Device device, NetworkState state, DateTimeOffset now) => Texts.Brief(ctx.Texts.DeviceStatus(device, state, now));

    /// <summary>A device and whether it would take a job now; a click opens it.</summary>
    private FlatButton Chip(SidebarDevice device, NetworkState state, DateTimeOffset now)
    {
        var p = ctx.Palette;
        var status = Parts.Text(Status(device.Device, state, now), 12, brush: p.TertiaryText);
        status.MaxWidth = 150 * Ui.Scale;
        var content = Parts.Stack(7, Orientation.Horizontal, Parts.Dot(p.For(device.State)), Parts.Mono(device.Device.Name, 12.5, p.Text), status);
        var chip = new FlatButton(p.Card, p.Hover, p.Selection, p.Text)
        {
            Content = content,
            Padding = new Thickness(12, 0, 13, 0),
            Height = 32 * Ui.Scale,
            CornerRadius = new CornerRadius(16 * Ui.Scale),
        };
        Microsoft.UI.Xaml.Automation.AutomationProperties.SetName(chip, device.Device.Name + ", " + status.Text);
        chip.Click += (_, _) => ctx.Actions.ShowDevice(device.Device.Name);
        return chip;
    }
}
