using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Input;
using PCN.Core.Display;
using PCN.Core.Models;
using PCN.Core.State;
using PCN.Tray.Services;

namespace PCN.Tray.Views;

/// <summary>
/// Navigation, the devices with their state and load of the last hour, and the connection to the
/// hub at the foot. A click on a device offers to pause, resume or wake it.
/// </summary>
internal sealed class SidebarView : Grid
{
    private readonly ViewContext ctx;
    private readonly Dictionary<PageKind, (FlatButton Button, FontIcon Icon, TextBlock Label)> nav = [];
    private readonly Border badge;
    private readonly TextBlock badgeText;
    private readonly StackPanel devices = new() { Spacing = 2 };
    private readonly Microsoft.UI.Xaml.Shapes.Ellipse footerDot;
    private readonly TextBlock footerText;
    private readonly Dictionary<string, DeviceRow> rows = [];
    private LoadHistory load = LoadHistory.Empty;
    private string shownOrder = "";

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
        navStack.Children.Add(NavItem(PageKind.Statistics, Glyphs.Statistics, t[TextKeys.NavStatistics]));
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

    private FlatButton NavItem(PageKind page, string glyph, string text, UIElement? trailing = null)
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
        // Ctrl+1 to Ctrl+6, in the order of the pages; the tooltip that comes with it says so.
        button.KeyboardAccelerators.Add(new KeyboardAccelerator
        {
            Key = Windows.System.VirtualKey.Number1 + nav.Count,
            Modifiers = Windows.System.VirtualKeyModifiers.Control,
        });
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
            button.Selected = on ? p.Selection : null;
            icon.Foreground = on ? p.Accent : p.SecondaryText;
            label.Foreground = on ? p.Text : p.SecondaryText;
        }
    }

    public void SetLoad(LoadHistory history)
    {
        load = history;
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

        // The rows stay and are filled anew: replacing them with every change of the load would drop
        // the highlight and the tooltip under the pointer several times a minute.
        var order = string.Join("|", model.Devices.Select(d => d.Device.Name));
        var note = model.Devices.Count > 0 || connected || state.Connection == ConnectionState.Starting ? null
            // Without the hub there is no list; say so rather than leave an empty space,
            // and name what is missing: the hub, or the agent in front of it.
            : t[state.Connection == ConnectionState.Connected ? TextKeys.DevicesWithoutHub : TextKeys.DevicesWithoutAgent];
        if (order + note != shownOrder)
        {
            shownOrder = order + note;
            devices.Children.Clear();
            foreach (var gone in rows.Keys.Except(model.Devices.Select(d => d.Device.Name)).ToList()) rows.Remove(gone);
            foreach (var device in model.Devices)
            {
                if (!rows.TryGetValue(device.Device.Name, out var row)) rows[device.Device.Name] = row = new DeviceRow(ctx, device.Device.Name);
                devices.Children.Add(row.Button);
            }
            if (note is not null)
            {
                var line = Parts.Wrapping(note, 12, p.TertiaryText);
                line.Margin = new Thickness(10, 2, 10, 0);
                devices.Children.Add(line);
            }
        }
        foreach (var device in model.Devices) rows[device.Device.Name].Show(device, state, now);
    }

    /// <summary>A device: its state, name and load, what it does and its load over the last hour.</summary>
    private sealed class DeviceRow
    {
        private readonly ViewContext ctx;
        private readonly Grid grid = Parts.Columns(Parts.Auto, Parts.Star, Parts.Auto);
        private readonly Microsoft.UI.Xaml.Shapes.Ellipse dot;
        private readonly TextBlock load, status;
        private Sparkline? sparkline;
        private IReadOnlyList<double?> curve = [];
        private (string?, bool, bool, bool, bool)? menuFor;

        public DeviceRow(ViewContext ctx, string name)
        {
            this.ctx = ctx;
            var p = ctx.Palette;
            grid.ColumnSpacing = 8;
            grid.RowDefinitions.Add(new RowDefinition { Height = Parts.Auto });
            grid.RowDefinitions.Add(new RowDefinition { Height = Parts.Auto });
            grid.RowSpacing = 2;
            dot = Parts.Dot(p.Paused);
            load = Parts.Text("", 12, brush: p.SecondaryText).At(2);
            status = Parts.Text("", 12, brush: p.TertiaryText).At(1, 1);
            grid.Children.Add(dot);
            grid.Children.Add(Parts.Mono(name, 12.5, p.Text, FontWeights.Medium).At(1));
            grid.Children.Add(load);
            grid.Children.Add(status);
            Button = Parts.RowButton(grid, name, p, new Thickness(10, 7, 10, 7));
            // A left click opens the same menu: a row that lights up should do something.
            Button.Click += (_, _) => Button.ContextFlyout?.ShowAt(Button);
        }

        public FlatButton Button { get; }

        public void Show(SidebarDevice d, NetworkState state, DateTimeOffset now)
        {
            var p = ctx.Palette;
            var t = ctx.Texts;
            var known = d.State != DeviceShow.NotSetUp;
            dot.Fill = p.For(d.State);
            load.Text = d.Load is null ? "" : t.LoadLabel(d.Device.Load);
            Tip(load, d.Load is null ? null : t.LoadDetail(d.Device.Load));
            var what = known ? t.DeviceStatus(d.Device, state, now) : t[TextKeys.DeviceNotSetUp];
            status.Text = Texts.Brief(what);
            Tip(status, what);
            grid.Opacity = known ? 1 : 0.55;

            var points = known ? d.Curve : [];
            if (!points.SequenceEqual(curve) || (sparkline is not null && !Equals(sparkline.Tag, d.Device.Color)))
            {
                curve = points;
                if (sparkline is not null) grid.Children.Remove(sparkline);
                sparkline = null;
                // Without a curve, as for a device that has been off for an hour, the line gets its room.
                var drawn = points.Any(point => point is not null);
                Grid.SetColumnSpan(status, drawn ? 1 : 2);
                if (drawn) sparkline = new Sparkline(points, p.Device(d.Device.Color, d.Device.Name), 56, 16) { VerticalAlignment = VerticalAlignment.Center, Tag = d.Device.Color }.At(2, 1);
                if (drawn) grid.Children.Add(sparkline);
            }

            // An open menu stays as it is; it is made again only when it would offer something else.
            var offers = (d.Device.Name, known, d.Device.RunsJobs, d.Device.Paused.IsPaused(), !d.Device.Online && d.Device.Wakeable);
            if (offers == menuFor) return;
            menuFor = offers;
            Button.ContextFlyout = known && (d.Device.RunsJobs || d.Device.Wakeable) ? Menu(d.Device) : null;
        }

        private static void Tip(TextBlock text, string? tip)
        {
            if (ToolTipService.GetToolTip(text) as string != tip) ToolTipService.SetToolTip(text, tip);
        }

        /// <summary>Pause or resume, and for a sleeping device that can be woken, Wake up.</summary>
        private MenuFlyout Menu(Device device)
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
}
