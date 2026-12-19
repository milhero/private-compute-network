using System.Globalization;
using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using PCN.Core.Display;
using PCN.Core.Models;
using PCN.Core.State;
using PCN.Tray.Services;

namespace PCN.Tray.Views;

/// <summary>
/// Navigation, the devices with their state and load of the last hour, and the connection to the
/// hub at the foot. A right click on a device pauses or resumes it.
/// </summary>
internal sealed class SidebarView : Grid
{
    private readonly ViewContext ctx;
    private readonly Dictionary<PageKind, (Button Button, FontIcon Icon, TextBlock Label)> nav = [];
    private readonly Border badge;
    private readonly TextBlock badgeText;
    private readonly StackPanel devices = new() { Spacing = 2 };
    private readonly Microsoft.UI.Xaml.Shapes.Ellipse footerDot;
    private readonly TextBlock footerText;
    private LoadHistory load = LoadHistory.Empty;
    private string shownDevices = "";

    public SidebarView(ViewContext ctx)
    {
        this.ctx = ctx;
        var p = ctx.Palette;
        var t = ctx.Texts;
        Width = Ui.SidebarWidth;
        Background = p.Sidebar;
        BorderBrush = p.Line;
        BorderThickness = new Thickness(0, 0, 1, 0);
        Padding = new Thickness(12, 8, 12, 14);
        RowDefinitions.Add(new RowDefinition { Height = Parts.Auto });
        RowDefinitions.Add(new RowDefinition { Height = Parts.Auto });
        RowDefinitions.Add(new RowDefinition { Height = Parts.Star });
        RowDefinitions.Add(new RowDefinition { Height = Parts.Auto });

        var navStack = new StackPanel { Spacing = 2 };
        badgeText = Parts.Text("", 11.5, brush: p.SecondaryText);
        badgeText.HorizontalAlignment = HorizontalAlignment.Center;
        badge = new Border
        {
            MinWidth = 18,
            Height = 18,
            CornerRadius = new CornerRadius(9),
            Background = p.Selection,
            Padding = new Thickness(5, 0, 5, 0),
            Child = badgeText,
            VerticalAlignment = VerticalAlignment.Center,
            Visibility = Visibility.Collapsed,
        };
        navStack.Children.Add(NavItem(PageKind.Overview, Glyphs.Home, t[TextKeys.NavOverview]));
        navStack.Children.Add(NavItem(PageKind.Jobs, Glyphs.Jobs, t[TextKeys.Jobs], badge));
        navStack.Children.Add(NavItem(PageKind.History, Glyphs.History, t[TextKeys.NavHistory]));
        navStack.Children.Add(NavItem(PageKind.Projects, Glyphs.Projects, t[TextKeys.NavProjects]));
        navStack.Children.Add(NavItem(PageKind.Settings, Glyphs.Settings, t[TextKeys.Settings]));
        Children.Add(navStack);

        var label = Parts.Caption(t[TextKeys.Devices], p).At(0, 1);
        label.Margin = new Thickness(10, 18, 10, 6);
        Children.Add(label);
        Children.Add(new ScrollViewer { Content = devices, VerticalScrollBarVisibility = ScrollBarVisibility.Auto }.At(0, 2));

        footerDot = Parts.Dot(p.Paused);
        footerText = Parts.Text("", 12, brush: p.SecondaryText);
        var footer = Parts.Stack(8, Orientation.Horizontal, footerDot, footerText).At(0, 3);
        footer.Margin = new Thickness(10, 10, 10, 0);
        Children.Add(footer);
    }

    private Button NavItem(PageKind page, string glyph, string text, UIElement? trailing = null)
    {
        var p = ctx.Palette;
        var icon = Parts.Glyph(glyph, 15, p.SecondaryText);
        var label = Parts.Text(text, 13.5, brush: p.SecondaryText);
        var row = Parts.Columns(Parts.Auto, Parts.Star, Parts.Auto);
        row.ColumnSpacing = 11;
        row.Children.Add(icon);
        row.Children.Add(label.At(1));
        if (trailing is FrameworkElement end) row.Children.Add(end.At(2));
        var button = Parts.RowButton(row, text, p, new Thickness(10, 0, 10, 0));
        button.Height = 34 * Ui.Scale;
        button.Click += (_, _) => ctx.Actions.Navigate(page);
        nav[page] = (button, icon, label);
        return button;
    }

    /// <summary>Marks the open page: the selection surface and the icon in the accent, no stripe.</summary>
    public void Select(PageKind page)
    {
        var p = ctx.Palette;
        foreach (var (kind, (button, icon, label)) in nav)
        {
            var on = kind == page;
            button.Background = on ? p.Selection : p.Clear;
            icon.Foreground = on ? p.Accent : p.SecondaryText;
            label.Foreground = on ? p.Text : p.SecondaryText;
            AutomationProperties.SetItemStatus(button, on ? "selected" : "");
        }
    }

    public void SetLoad(LoadHistory history)
    {
        load = history;
        shownDevices = "";
        Render(ctx.Model.State, DateTimeOffset.Now);
    }

    public void Render(NetworkState state, DateTimeOffset now)
    {
        var p = ctx.Palette;
        var t = ctx.Texts;
        var model = Sidebar.Build(state, load, now);
        badgeText.Text = model.Waiting.ToString(t.Culture);
        badge.Visibility = model.Waiting > 0 ? Visibility.Visible : Visibility.Collapsed;

        var connected = state.Connection == ConnectionState.Connected && state.HubReachable;
        footerDot.Fill = connected ? p.Success : state.Connection == ConnectionState.Starting ? p.Paused : p.Failure;
        footerText.Text = connected ? t[TextKeys.FooterConnected] : t.HeaderTitle(state);
        ToolTipService.SetToolTip(footerText, state.ThisDevice?.Hub);

        // An offline device says since when; that text moves on once a minute.
        var key = string.Join("|", model.Devices.Select(d => $"{d.Device.Name}{d.State}{d.Load:0}{d.Device.Color}{d.Device.Paused}{d.Device.BlockedReason?.Code}"
            + (d.Device.Online ? "" : (now.ToUnixTimeSeconds() / 60).ToString(CultureInfo.InvariantCulture)))) + connected;
        if (key == shownDevices) return;
        shownDevices = key;
        devices.Children.Clear();
        foreach (var device in model.Devices) devices.Children.Add(DeviceRow(device, state, now));
        // Without the hub there is no list; say so rather than leave an empty space,
        // and name what is missing: the hub, or the agent in front of it.
        if (model.Devices.Count == 0 && !connected && state.Connection != ConnectionState.Starting)
        {
            var missing = state.Connection == ConnectionState.Connected ? TextKeys.DevicesWithoutHub : TextKeys.DevicesWithoutAgent;
            var note = Parts.Wrapping(t[missing], 12, p.TertiaryText);
            note.Margin = new Thickness(10, 2, 10, 0);
            devices.Children.Add(note);
        }
    }

    private Button DeviceRow(SidebarDevice d, NetworkState state, DateTimeOffset now)
    {
        var p = ctx.Palette;
        var t = ctx.Texts;
        var color = p.Device(d.Device.Color, d.Device.Name);
        var grid = Parts.Columns(Parts.Auto, Parts.Star, Parts.Auto);
        grid.ColumnSpacing = 8;
        grid.RowDefinitions.Add(new RowDefinition { Height = Parts.Auto });
        grid.RowDefinitions.Add(new RowDefinition { Height = Parts.Auto });
        grid.RowSpacing = 2;
        grid.Children.Add(Parts.Dot(p.For(d.State)).At(0));
        grid.Children.Add(Parts.Mono(d.Device.Name, 12.5, p.Text, FontWeights.Medium).At(1));
        if (d.Load is { } percent) grid.Children.Add(Parts.Text(t.Percent(percent), 12, brush: p.SecondaryText).At(2));

        var status = d.State == DeviceShow.NotSetUp ? t[TextKeys.DeviceNotSetUp] : t.DeviceStatus(d.Device, state, now);
        var statusText = Parts.Text(status, 12, brush: p.TertiaryText).At(1, 1);
        ToolTipService.SetToolTip(statusText, status);
        grid.Children.Add(statusText);
        if (d.State != DeviceShow.NotSetUp) grid.Children.Add(new Sparkline(d.Curve, color, 56, 16) { VerticalAlignment = VerticalAlignment.Center }.At(2, 1));

        var button = Parts.RowButton(grid, d.Device.Name, p, new Thickness(10, 7, 10, 7));
        if (d.State == DeviceShow.NotSetUp) button.Opacity = 0.55;
        if (d.State != DeviceShow.NotSetUp && (d.Device.RunsJobs || d.Device.Wakeable)) button.ContextFlyout = DeviceMenu(d.Device);
        return button;
    }

    /// <summary>Pause or resume, and for a sleeping device that can be woken, Wake up.</summary>
    private MenuFlyout DeviceMenu(Device device)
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
        }
        else
        {
            var pause = new MenuFlyoutSubItem { Text = t[TextKeys.PauseDevice], Icon = new FontIcon { Glyph = Glyphs.Pause } };
            var now = new MenuFlyoutItem { Text = t[TextKeys.PauseNow] };
            now.Click += (_, _) => ctx.Actions.PauseDevice(device.Name, PauseMode.Now);
            var after = new MenuFlyoutItem { Text = t[TextKeys.PauseAfterJob] };
            after.Click += (_, _) => ctx.Actions.PauseDevice(device.Name, PauseMode.AfterJob);
            pause.Items.Add(now);
            pause.Items.Add(after);
            menu.Items.Add(pause);
        }
        return menu;
    }
}
