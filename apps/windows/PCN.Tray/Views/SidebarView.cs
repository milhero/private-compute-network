using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Input;
using PCN.Core.Display;
using PCN.Core.Models;
using PCN.Core.State;

namespace PCN.Tray.Views;

/// <summary>
/// The pages, the devices in a fixed order with what they do, and at the foot the settings and the
/// connection to the hub. A click on a device opens its page, a right click offers what can be done.
/// </summary>
internal sealed class SidebarView : Grid
{
    private readonly ViewContext ctx;
    private readonly Dictionary<PageKind, (FlatButton Button, FontIcon Icon, TextBlock Label)> nav = [];
    private readonly TextBlock waiting;
    private readonly StackPanel devices = new() { Spacing = 2 };
    private readonly StateMark footerMark;
    private readonly TextBlock footerText;
    private readonly Dictionary<string, DeviceRow> rows = [];
    private string shownOrder = "";
    private string? open;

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

        waiting = Parts.Text("", 13, brush: p.SecondaryText);
        Children.Add(Parts.Stack(2, Orientation.Vertical,
            NavItem(PageKind.Now, Glyphs.Now, t[TextKeys.NavNow], waiting),
            NavItem(PageKind.History, Glyphs.History, t[TextKeys.NavHistory]),
            NavItem(PageKind.Statistics, Glyphs.Statistics, t[TextKeys.NavStatistics])));

        var label = Parts.Caption(t[TextKeys.Devices], p).At(0, 1);
        label.Margin = new Thickness(10, 20, 10, 6);
        Children.Add(label);
        Children.Add(new ScrollViewer { Content = devices, VerticalScrollBarVisibility = ScrollBarVisibility.Auto }.At(0, 2));

        footerMark = new StateMark(p, Mark.Away);
        footerText = Parts.Text("", 12, brush: p.SecondaryText);
        var hub = Parts.Marked(footerMark, footerText);
        hub.Margin = new Thickness(12, 12, 10, 0);
        Children.Add(Parts.Stack(0, Orientation.Vertical, NavItem(PageKind.Settings, Glyphs.Settings, t[TextKeys.Settings]), hub).At(0, 3));
    }

    private FlatButton NavItem(PageKind page, string glyph, string text, UIElement? trailing = null)
    {
        var p = ctx.Palette;
        var icon = Parts.Glyph(glyph, 15, p.SecondaryText);
        var label = Parts.Text(text, 13, brush: p.SecondaryText);
        var row = Parts.Columns(Parts.Auto, Parts.Star, Parts.Auto);
        row.ColumnSpacing = 11;
        row.Children.Add(icon);
        row.Children.Add(label.At(1));
        if (trailing is FrameworkElement end) row.Children.Add(end.At(2));
        var button = Parts.RowButton(row, text, p, new Thickness(10, 0, 10, 0));
        button.Height = 34 * Ui.Scale;
        button.Click += (_, _) => ctx.Actions.Navigate(page);
        // Ctrl+1 to Ctrl+4, in the order of the pages; the tooltip that comes with it says so.
        button.KeyboardAccelerators.Add(new KeyboardAccelerator
        {
            Key = Windows.System.VirtualKey.Number1 + nav.Count,
            Modifiers = Windows.System.VirtualKeyModifiers.Control,
        });
        nav[page] = (button, icon, label);
        return button;
    }

    /// <summary>Marks the open page: the selection surface and the words in the text colour.</summary>
    public void Select(PageKind page, string? device)
    {
        open = device;
        var p = ctx.Palette;
        foreach (var (kind, (button, icon, label)) in nav)
        {
            var on = kind == page;
            button.Selected = on ? p.Selection : null;
            icon.Foreground = label.Foreground = on ? p.Text : p.SecondaryText;
        }
        foreach (var (name, row) in rows) row.Button.Selected = name == open ? p.Selection : null;
    }

    public void Render(NetworkState state, DateTimeOffset now)
    {
        var p = ctx.Palette;
        var t = ctx.Texts;
        var model = Sidebar.Build(state);
        waiting.Text = model.Waiting > 0 ? string.Format(t.Culture, t[TextKeys.NavWaiting], model.Waiting) : "";

        var connected = state.Connection == ConnectionState.Connected && state.HubReachable;
        footerMark.Show(connected ? Mark.Done : state.Connection is ConnectionState.Starting or ConnectionState.NotConfigured ? Mark.Away : Mark.Failed);
        footerText.Text = connected ? t[TextKeys.FooterConnected] : t.HeaderTitle(state);
        ToolTipService.SetToolTip(footerText, state.ThisDevice?.Hub);

        // The rows stay and are filled anew: replacing them with every change of the load would drop
        // the highlight and the tooltip under the pointer several times a minute.
        var order = string.Join("|", model.Devices.Select(d => d.Device.Name));
        var note = model.Devices.Count > 0 || connected || state.Connection == ConnectionState.Starting ? null
            // Without the hub there is no list; say so rather than leave an empty space,
            // and name what is missing: the hub, or the agent in front of it.
            : t.NoDevices(state);
        if (order + note != shownOrder)
        {
            shownOrder = order + note;
            devices.Children.Clear();
            foreach (var gone in rows.Keys.Except(model.Devices.Select(d => d.Device.Name)).ToList()) rows.Remove(gone);
            foreach (var device in model.Devices)
            {
                if (!rows.TryGetValue(device.Device.Name, out var row))
                {
                    rows[device.Device.Name] = row = new DeviceRow(ctx, device.Device.Name);
                    row.Button.Selected = device.Device.Name == open ? p.Selection : null;
                }
                devices.Children.Add(row.Button);
            }
            if (note is not null)
            {
                var line = Parts.Wrapping(note, 12, p.SecondaryText);
                line.Margin = new Thickness(10, 2, 10, 0);
                devices.Children.Add(line);
            }
        }
        foreach (var device in model.Devices) rows[device.Device.Name].Show(device, state, now);
    }

    /// <summary>A device: its state, name and load, and below them what it does.</summary>
    private sealed class DeviceRow
    {
        private readonly ViewContext ctx;
        private readonly Grid grid = Parts.Columns(Parts.Auto, Parts.Star, Parts.Auto);
        private readonly StateMark mark;
        private readonly TextBlock load, status;
        private string? menuFor;

        public DeviceRow(ViewContext ctx, string name)
        {
            this.ctx = ctx;
            var p = ctx.Palette;
            grid.ColumnSpacing = 8;
            grid.RowDefinitions.Add(new RowDefinition { Height = Parts.Auto });
            grid.RowDefinitions.Add(new RowDefinition { Height = Parts.Auto });
            grid.RowSpacing = 2;
            mark = new StateMark(p, Mark.Away);
            load = Parts.Text("", 12, brush: p.SecondaryText).At(2);
            status = Parts.Text("", 12, brush: p.SecondaryText).At(1, 1).Span(2);
            grid.Children.Add(mark);
            grid.Children.Add(Parts.Mono(name, 13, p.Text).At(1));
            grid.Children.Add(load);
            grid.Children.Add(status);
            Button = Parts.RowButton(grid, name, p, new Thickness(10, 7, 10, 7));
            Button.Click += (_, _) => ctx.Actions.ShowDevice(name);
        }

        public FlatButton Button { get; }

        public void Show(SidebarDevice d, NetworkState state, DateTimeOffset now)
        {
            var p = ctx.Palette;
            var t = ctx.Texts;
            var known = d.State != DeviceShow.NotSetUp;
            var until = t.ExtensionMark(d.Device, now);
            mark.Show(until is not null && d.State != DeviceShow.Computing ? Mark.Special : Marks.Of(d.State));
            load.Text = d.Load is null ? "" : t.LoadLabel(d.Device.Load);
            Tip(load, d.Load is null ? null : t.LoadDetail(d.Device.Load));
            var what = known ? t.DeviceStatus(d.Device, state, now) : t[TextKeys.DeviceNotSetUp];
            // The exception is what the reader looks for, so it takes the line.
            status.Text = until is null ? Texts.Brief(what) : t.ExtensionShort(d.Device, now);
            status.Foreground = until is null ? p.SecondaryText : p.Attention;
            Tip(status, until is null ? what : t.ExtensionNote(d.Device, now) + "\n" + what);
            grid.Opacity = known ? 1 : 0.55;
            // A device that never reported has nothing to show on a page of its own.
            Button.IsEnabled = known;

            // An open menu stays as it is; it is made again only when it would offer something else.
            var offers = DeviceMenu.Key(d.Device, now) + known;
            if (offers == menuFor) return;
            menuFor = offers;
            Button.ContextFlyout = known && (d.Device.RunsJobs || d.Device.Wakeable) ? DeviceMenu.Create(ctx, d.Device, now) : null;
        }

        private static void Tip(TextBlock text, string? tip)
        {
            if (ToolTipService.GetToolTip(text) as string != tip) ToolTipService.SetToolTip(text, tip);
        }
    }
}
