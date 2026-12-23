using System.Diagnostics;
using System.Reflection;
using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using PCN.Core.Design;
using PCN.Core.Display;
using PCN.Core.LocalApi;
using PCN.Core.Models;
using PCN.Core.Settings;
using PCN.Core.State;
using PCN.Tray.Services;

namespace PCN.Tray.Views;

/// <summary>
/// The settings in six tabs. App settings are kept locally; this PC's limits go to the agent when
/// a control is let go, and a refusal puts the control back with the agent's reason below it;
/// device colours and automatic waking go to the hub and apply on every device.
/// </summary>
internal sealed class SettingsScreen : Screen
{
    private enum Tab
    {
        General,
        Appearance,
        ThisPc,
        Notifications,
        Network,
        About,
    }

    /// <summary>The tab stays open when the window is rebuilt, e.g. after a change of language.</summary>
    private static Tab lastTab = Tab.General;

    private readonly SettingRows rows;
    private readonly StackPanel body = new() { Spacing = 24, MaxWidth = 860, HorizontalAlignment = HorizontalAlignment.Left };
    private readonly Dictionary<Tab, (Button Button, TextBlock Label, Border Line)> tabs = [];
    private Tab tab = lastTab;
    private LocalSettings? local;
    private string? localError;
    private string? manageProblem;
    private readonly AgentChange change = new();
    private string shown = "";

    public SettingsScreen(ViewContext ctx) : base(ctx, ctx.Texts[TextKeys.Settings])
    {
        rows = new SettingRows(P);
        HeaderRow.RowDefinitions.Add(new RowDefinition { Height = Parts.Auto });
        HeaderRow.RowDefinitions.Add(new RowDefinition { Height = Parts.Auto });
        HeaderRow.Padding = new Thickness(Ui.PagePadding, 22, Ui.PagePadding, 0);
        var bar = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 4, Margin = new Thickness(-10, 14, 0, 0) };
        AddTab(bar, Tab.General, TextKeys.SettingsGeneral);
        AddTab(bar, Tab.Appearance, TextKeys.SettingsAppearance);
        AddTab(bar, Tab.ThisPc, TextKeys.SettingsThisPc);
        AddTab(bar, Tab.Notifications, TextKeys.SettingsNotifications);
        AddTab(bar, Tab.Network, TextKeys.SettingsNetwork);
        AddTab(bar, Tab.About, TextKeys.SettingsAbout);
        var line = Parts.Hairline(P);
        var strip = new Grid { MaxWidth = body.MaxWidth, HorizontalAlignment = HorizontalAlignment.Left }.At(0, 1);
        Grid.SetColumnSpan(strip, 2);
        strip.Children.Add(line);
        line.VerticalAlignment = VerticalAlignment.Bottom;
        strip.Children.Add(bar);
        HeaderRow.Children.Add(strip);
        Scroller.Padding = new Thickness(Ui.PagePadding, 20, Ui.PagePadding, Ui.PagePadding);
        Scroller.Content = body;
        // All groups as wide as the page allows, up to a readable width, flush left.
        Scroller.SizeChanged += (_, e) => body.Width = strip.Width = Math.Max(0, Math.Min(body.MaxWidth, e.NewSize.Width - 2 * Ui.PagePadding));
        Select(tab);
    }

    private void AddTab(StackPanel bar, Tab kind, string key)
    {
        var label = Parts.Text(T[key], 13.5, brush: P.SecondaryText);
        var underline = new Border { Height = 2, CornerRadius = new CornerRadius(1), Background = P.Clear, Margin = new Thickness(10, 0, 10, 0) };
        var stack = new StackPanel { Spacing = 8 };
        label.Margin = new Thickness(10, 6, 10, 0);
        stack.Children.Add(label);
        stack.Children.Add(underline);
        var button = Parts.RowButton(stack, T[key], P, new Thickness(0));
        button.Click += (_, _) => Select(kind);
        tabs[kind] = (button, label, underline);
        bar.Children.Add(button);
    }

    /// <summary>The open tab has its name in the text colour and a neutral line under it; no accent.</summary>
    private void Select(Tab kind)
    {
        tab = lastTab = kind;
        foreach (var (k, (button, label, line)) in tabs)
        {
            var on = k == kind;
            label.Foreground = on ? P.Text : P.SecondaryText;
            label.FontWeight = on ? FontWeights.SemiBold : FontWeights.Normal;
            line.Background = on ? P.Text : P.Clear;
            AutomationProperties.SetItemStatus(button, on ? "selected" : "");
        }
        shown = "";
        Render(Ctx.Model.State, DateTimeOffset.Now);
        Scroller.ChangeView(null, 0, null, disableAnimation: true);
    }

    public override void Reload() => Load(() => Ctx.Data.Api.GetSettingsAsync(),
        settings =>
        {
            local = settings;
            localError = null;
            shown = "";
            Render(Ctx.Model.State, DateTimeOffset.Now);
        },
        message =>
        {
            localError = message;
            shown = "";
            Render(Ctx.Model.State, DateTimeOffset.Now);
        },
        kind: "settings");

    /// <summary>A finished job changes nothing here but the cache; the open tab keeps its controls.</summary>
    public override void Refresh()
    {
    }

    public override void Render(NetworkState state, DateTimeOffset now)
    {
        // Each tab redraws only when what it shows changed, so a control is never replaced under the pointer.
        var key = tab + "|" + tab switch
        {
            Tab.Appearance => string.Join(",", state.Devices.Select(d => d.Name + d.Color)),
            Tab.ThisPc => $"{state.Paused}{state.ThisDeviceName}{state.ThisDeviceEntry?.Os}{local is null}{localError}{state.RunningJobs.Count(j => j.Device == state.ThisDeviceName) > 0}",
            Tab.Network => $"{manageProblem}{state.HubReachable}{state.ThisDevice?.Hub}{state.ThisDevice?.ConnectedSince}" +
                string.Join(",", state.Devices.Select(d => $"{d.Name}{d.Online}{d.Version}{d.Wakeable}{d.AutoWake}{d.LastSeen?.ToUnixTimeSeconds() / 60}{string.Join("+", d.Roles)}")),
            Tab.About => state.ThisDevice?.AgentVersion ?? "",
            _ => "",
        };
        if (key == shown) return;
        shown = key;
        body.Children.Clear();
        foreach (var part in tab switch
                 {
                     Tab.General => General(),
                     Tab.Appearance => Appearance(state),
                     Tab.ThisPc => ThisPc(state),
                     Tab.Notifications => Notifications(),
                     Tab.Network => Network(state, now),
                     _ => About(state),
                 })
            body.Children.Add(part);
    }

    private AppSettings S => Ctx.Settings.Current;

    private void Change(Func<AppSettings, AppSettings> change, bool restyle = false)
    {
        Ctx.Settings.Update(change);
        // Rebuilt after this event has finished, not from inside the control that raised it.
        if (restyle) Ctx.Dispatcher.TryEnqueue(() => Ctx.Actions.Restyle());
    }

    // MARK: General

    private IEnumerable<FrameworkElement> General()
    {
        var language = rows.Choice(T[TextKeys.Language], [T[TextKeys.LanguageSystem], T[TextKeys.LanguageDe], T[TextKeys.LanguageEn]],
            (int)S.Language, i => Change(s => s with { Language = (AppLanguage)i }, restyle: true));
        var formats = rows.Choice(T[TextKeys.Formats], [T[TextKeys.FormatsLanguage], T[TextKeys.FormatsSystem]],
            (int)S.Formats, i => Change(s => s with { Formats = (FormatSource)i }, restyle: true));
        yield return rows.Group(null, rows.Row(T[TextKeys.Language], null, language), rows.Row(T[TextKeys.Formats], null, formats));

        Row? startRow = null;
        ToggleSwitch? start = null;
        start = rows.Toggle(T[TextKeys.StartWithWindows], LoginItem.IsEnabled, on =>
        {
            if (change.IsQuiet) return;
            var done = LoginItem.Set(on);
            if (!done) change.Quietly(() => start!.IsOn = LoginItem.IsEnabled);
            startRow!.Problem(done ? null : T[TextKeys.StartWithWindowsFailed]);
        });
        startRow = rows.Row(T[TextKeys.StartWithWindows], T[TextKeys.StartWithWindowsDetail], start);
        var close = rows.Choice(T[TextKeys.CloseWindow], [T[TextKeys.CloseWindowTray], T[TextKeys.CloseWindowQuit]],
            S.CloseToTray ? 0 : 1, i => Change(s => s with { CloseToTray = i == 0 }));
        yield return rows.Group(null, startRow, rows.Row(T[TextKeys.CloseWindow], null, close));
    }

    // MARK: Appearance

    private IEnumerable<FrameworkElement> Appearance(NetworkState state)
    {
        var mode = new Segmented(P, T[TextKeys.Theme], T[TextKeys.ThemeSystem], T[TextKeys.ThemeLight], T[TextKeys.ThemeDark]);
        mode.Select((int)S.Theme, raise: false);
        mode.SelectionChanged += (_, i) => Change(s => s with { Theme = (AppTheme)i }, restyle: true);

        var swatches = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 8 };
        foreach (var name in Tokens.AccentNames) swatches.Children.Add(Swatch(name));

        var size = new Segmented(P, T[TextKeys.FontSize], T[TextKeys.FontSizeSmall], T[TextKeys.FontSizeNormal], T[TextKeys.FontSizeLarge]);
        size.Select((int)S.FontSize, raise: false);
        size.SelectionChanged += (_, i) => Change(s => s with { FontSize = (Core.Settings.FontSize)i }, restyle: true);

        yield return rows.Group(null,
            rows.Row(T[TextKeys.Theme], null, mode),
            rows.Row(T[TextKeys.Accent], T.ColorName(P.AccentName), swatches),
            rows.Row(T[TextKeys.FontSize], null, size));

        if (state.Devices.Count == 0) yield break;
        var devices = state.SortedDevices.Select(DeviceColor).ToArray<FrameworkElement?>();
        yield return rows.Group(T[TextKeys.DeviceColors], devices);
        yield return rows.Note(T[TextKeys.DeviceColorsNote]);
    }

    private Button Swatch(string name)
    {
        var chosen = name == P.AccentName;
        var fill = P.AccentOf(name);
        var button = new Button
        {
            Width = 26,
            Height = 26,
            Padding = new Thickness(0),
            CornerRadius = new CornerRadius(13),
            Background = fill,
            BorderBrush = chosen ? P.Text : P.Line,
            BorderThickness = new Thickness(chosen ? 2 : 1),
            Content = chosen ? Parts.Glyph(Glyphs.Check, 11, Luminance(fill) > 0.6 ? new Microsoft.UI.Xaml.Media.SolidColorBrush(Microsoft.UI.Colors.Black) : new Microsoft.UI.Xaml.Media.SolidColorBrush(Microsoft.UI.Colors.White)) : null,
        };
        Parts.Paint(button, fill, fill, fill, P.Text, hoverOpacity: true);
        ToolTipService.SetToolTip(button, T.ColorName(name));
        AutomationProperties.SetName(button, T.ColorName(name));
        if (chosen) AutomationProperties.SetItemStatus(button, "selected");
        button.Click += (_, _) => Change(s => s with { Accent = name }, restyle: true);
        return button;
    }

    private static double Luminance(Microsoft.UI.Xaml.Media.SolidColorBrush brush) =>
        (0.2126 * brush.Color.R + 0.7152 * brush.Color.G + 0.0722 * brush.Color.B) / 255;

    private Row DeviceColor(Device device)
    {
        var current = device.Color is { } c && Tokens.DeviceNames.Contains(c) ? c : null;
        var box = new ComboBox { MinWidth = 160, VerticalAlignment = VerticalAlignment.Center };
        foreach (var name in Tokens.DeviceNames)
        {
            var item = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 8 };
            item.Children.Add(Parts.Dot(P.Device(name, device.Name), 10));
            item.Children.Add(Parts.Text(T.ColorName(name), 13.5, brush: P.Text));
            AutomationProperties.SetName(item, T.ColorName(name));
            box.Items.Add(item);
        }
        var shownColor = current ?? Palette.StableDeviceColor(device.Name);
        box.SelectedIndex = Tokens.DeviceNames.ToList().IndexOf(shownColor);
        AutomationProperties.SetName(box, device.Name);

        var row = rows.Row(device.Name, null, box);
        row.Label.FontFamily = Ui.Mono;
        var previous = box.SelectedIndex;
        box.SelectionChanged += async (_, _) =>
        {
            if (box.SelectedIndex < 0 || box.SelectedIndex == previous) return;
            var color = Tokens.DeviceNames[box.SelectedIndex];
            row.Problem(null);
            try
            {
                await Ctx.Data.Api.SetColorAsync(device.Name, color);
                previous = box.SelectedIndex;
                Ctx.Data.Invalidate();
                await Ctx.Model.RefreshAsync();
            }
            catch (BackendException e)
            {
                box.SelectedIndex = previous;
                row.Problem(string.Format(T.Culture, T[TextKeys.SettingRefused], T.LoadProblem(e)));
            }
        };
        return row;
    }

    // MARK: This PC

    private IEnumerable<FrameworkElement> ThisPc(NetworkState state)
    {
        yield return rows.Group(null, Compute(state), rows.Row(T[TextKeys.DeviceName], state.ThisDeviceName ?? T[TextKeys.Unknown]));

        if (local is not { } s)
        {
            if (localError is { } message)
                yield return Failure(string.Format(T.Culture, T[TextKeys.SettingsUnavailable], message));
            yield break;
        }

        if (s.Modes.Count > 0)
        {
            var radios = new StackPanel { Spacing = 4, Padding = new Thickness(0, 10, 0, 10) };
            var buttons = new Dictionary<WhileActive, RadioButton>();
            var modeRow = rows.Row(T[TextKeys.WhileActive]);
            var group = "while-active-" + GetHashCode();
            foreach (var mode in s.Modes)
            {
                var radio = new RadioButton
                {
                    GroupName = group,
                    IsChecked = mode == s.WhileActive,
                    Content = Parts.Stack(2, Orientation.Vertical,
                        Parts.Text(T.ModeName(mode), 14, brush: P.Text),
                        Parts.Wrapping(T.ModeDetail(mode), 12.5, P.SecondaryText)),
                    Padding = new Thickness(8, 2, 0, 6),
                };
                radio.Checked += (_, _) =>
                {
                    if (local?.WhileActive == mode) return;
                    Send(new LocalSettingsUpdate { WhileActive = mode }, "while_active", modeRow, () =>
                    {
                        if (local is { } agent && buttons.TryGetValue(agent.WhileActive, out var back)) back.IsChecked = true;
                    });
                };
                buttons[mode] = radio;
                radios.Children.Add(radio);
            }
            yield return rows.Group(T[TextKeys.WhileActive], radios);
        }

        var wsl = OperatingSystem.IsWindows() && state.ThisDeviceEntry?.Os == "linux";
        var (cpuMin, cpuMax) = DeviceSliders.Cpus(s);
        var cpuRow = rows.Row(T[TextKeys.LimitCpus], T.OfCores(DeviceSliders.CpuValue(s), s.Hardware.Cpus));
        var cpus = rows.Slider(T[TextKeys.LimitCpus], cpuMin, cpuMax, DeviceSliders.CpuValue(s),
            v => cpuRow.SetDetail(T.OfCores(v, s.Hardware.Cpus)),
            v => Send(new LocalSettingsUpdate { Cpus = v }, "limits.cpus", cpuRow, () => Reset(cpuRow, DeviceSliders.CpuValue(local!), v2 => T.OfCores(v2, s.Hardware.Cpus))));
        cpuRow.Children.Add(cpus.At(1));

        var (memMin, memMax) = DeviceSliders.MemoryGiB(s);
        var memRow = rows.Row(T[TextKeys.LimitMemory], T.OfMemory(DeviceSliders.Bytes(DeviceSliders.MemoryValue(s)), s.Hardware.Memory, wsl, s.Hardware.HostMemory));
        var memory = rows.Slider(T[TextKeys.LimitMemory], memMin, memMax, DeviceSliders.MemoryValue(s),
            v => memRow.SetDetail(T.OfMemory(DeviceSliders.Bytes(v), s.Hardware.Memory, wsl, s.Hardware.HostMemory)),
            v => Send(new LocalSettingsUpdate { Memory = DeviceSliders.Bytes(v) }, "limits.memory", memRow,
                () => Reset(memRow, DeviceSliders.MemoryValue(local!), v2 => T.OfMemory(DeviceSliders.Bytes(v2), s.Hardware.Memory, wsl, s.Hardware.HostMemory))));
        memRow.Children.Add(memory.At(1));

        Row? gpuRow = null;
        if (s.Hardware.Gpu)
        {
            ToggleSwitch? gpu = null;
            gpu = rows.Toggle(T[TextKeys.UseGpu], s.Limits.Gpu, on =>
            {
                if (local?.Limits.Gpu == on) return;
                Send(new LocalSettingsUpdate { Gpu = on }, "limits.gpu", gpuRow!, () => gpu!.IsOn = local?.Limits.Gpu ?? false);
            });
            gpuRow = rows.Row(T[TextKeys.UseGpu], null, gpu);
        }
        yield return rows.Group(T[TextKeys.Limits], cpuRow, memRow, gpuRow);

        var (cacheMin, cacheMax) = DeviceSliders.CacheGiB(s);
        var cacheRow = rows.Row(T[TextKeys.CacheLimit], CacheDetail(s, DeviceSliders.CacheValue(s)));
        var cache = rows.Slider(T[TextKeys.CacheLimit], cacheMin, cacheMax, DeviceSliders.CacheValue(s),
            v => cacheRow.SetDetail(CacheDetail(local ?? s, v)),
            v => Send(new LocalSettingsUpdate { CacheLimit = DeviceSliders.Bytes(v) }, "cache_limit", cacheRow,
                () => Reset(cacheRow, DeviceSliders.CacheValue(local!), v2 => CacheDetail(local!, v2))));
        var clear = Parts.Button(T[TextKeys.CacheClear], P);
        clear.Click += async (_, _) =>
        {
            clear.IsEnabled = false;
            try
            {
                var freed = await Ctx.Data.Api.ClearCacheAsync();
                cacheRow.Note(string.Format(T.Culture, T[TextKeys.CacheCleared], T.Bytes(freed)));
                local = await Ctx.Data.Api.GetSettingsAsync();
                cacheRow.SetDetail(CacheDetail(local, (int)Math.Round(cache.Value)));
            }
            catch (BackendException e)
            {
                cacheRow.Problem(e.Status == 409 ? T[TextKeys.CacheBusy] : T.SettingRefused(e, "cache_limit"));
            }
            finally
            {
                clear.IsEnabled = true;
            }
        };
        cacheRow.Children.Add(Parts.Stack(12, Orientation.Horizontal, cache, clear).At(1));
        yield return rows.Group(null, cacheRow);
    }

    private string CacheDetail(LocalSettings s, int limitGiB) =>
        string.Format(T.Culture, T[TextKeys.CacheUsed], T.Bytes(s.Hardware.CacheUsed)) + " · " +
        string.Format(T.Culture, T[TextKeys.OfMemory], T.Bytes(DeviceSliders.Bytes(limitGiB)), T.Bytes(s.Hardware.DiskFree + s.Hardware.CacheUsed));

    /// <summary>Puts a slider row back to the agent's value after a refusal.</summary>
    private static void Reset(Row row, int value, Func<int, string> detail)
    {
        var slider = row.Children.OfType<Slider>().FirstOrDefault()
            ?? row.Children.OfType<StackPanel>().SelectMany(p => p.Children.OfType<Slider>()).FirstOrDefault();
        if (slider is not null)
            SettingRows.Reset(slider, value);
        row.SetDetail(detail(value));
    }

    /// <summary>
    /// Sends a change to the agent. A refusal puts the control back to the agent's value without
    /// sending that again, and says below it what the agent allows for <paramref name="field"/>.
    /// </summary>
    private async void Send(LocalSettingsUpdate update, string field, Row row, Action undo)
    {
        if (change.IsQuiet) return;
        row.Problem(null);
        await change.SendAsync(async () => local = await Ctx.Data.Api.PutSettingsAsync(update), undo,
            e => row.Problem(e is null ? null : T.SettingRefused(e, field)));
    }

    private Row Compute(NetworkState state)
    {
        var paused = state.Paused;
        var detail = paused switch
        {
            PauseMode.Now => T[TextKeys.ComputeForNetworkPaused],
            PauseMode.AfterJob => T[TextKeys.ComputeForNetworkAfterJob],
            _ => T[TextKeys.ComputeForNetworkOn],
        };
        var quiet = false;
        ToggleSwitch? toggle = null;
        toggle = rows.Toggle(T[TextKeys.ComputeForNetwork], !paused.IsPaused(), async on =>
        {
            if (quiet) return;
            if (on)
            {
                Ctx.Actions.SetPause(PauseMode.Off);
                return;
            }
            var mode = await AskPause(state);
            if (mode is { } chosen)
            {
                Ctx.Actions.SetPause(chosen);
                return;
            }
            quiet = true;
            toggle!.IsOn = true;
            quiet = false;
        });
        toggle.IsEnabled = state.CanPause;
        return rows.Row(T[TextKeys.ComputeForNetwork], detail, toggle);
    }

    /// <summary>Now or after the running job; without a job on this PC there is nothing to ask.</summary>
    private async Task<PauseMode?> AskPause(NetworkState state)
    {
        if (!state.RunningJobs.Any(j => j.Device == state.ThisDeviceName) || XamlRoot is null) return PauseMode.Now;
        var dialog = new ContentDialog
        {
            XamlRoot = XamlRoot,
            RequestedTheme = P.IsLight ? ElementTheme.Light : ElementTheme.Dark,
            Title = T[TextKeys.PauseAskTitle],
            Content = T[TextKeys.PauseAskBody],
            PrimaryButtonText = T[TextKeys.PauseNow],
            SecondaryButtonText = T[TextKeys.PauseAfterJob],
            CloseButtonText = T[TextKeys.Cancel],
            DefaultButton = ContentDialogButton.Secondary,
        };
        return await dialog.ShowAsync() switch
        {
            ContentDialogResult.Primary => PauseMode.Now,
            ContentDialogResult.Secondary => PauseMode.AfterJob,
            _ => null,
        };
    }

    // MARK: Notifications

    private IEnumerable<FrameworkElement> Notifications()
    {
        yield return rows.Group(null,
            rows.Row(T[TextKeys.NotifyOnFail], null, rows.Toggle(T[TextKeys.NotifyOnFail], S.NotifyOnFail, on => Change(s => s with { NotifyOnFail = on }))),
            rows.Row(T[TextKeys.NotifyOnFinish], null, rows.Toggle(T[TextKeys.NotifyOnFinish], S.NotifyOnFinish, on => Change(s => s with { NotifyOnFinish = on }))));
    }

    // MARK: Network

    private IEnumerable<FrameworkElement> Network(NetworkState state, DateTimeOffset now)
    {
        var connected = state.HubReachable;
        var status = Parts.Stack(8, Orientation.Horizontal,
            Parts.Dot(connected ? P.Success : P.Failure),
            Parts.Text(connected ? T[TextKeys.HubConnected] : T[TextKeys.HubNotConnected], 14, brush: P.Text));
        var address = Parts.Mono(state.ThisDevice?.Hub ?? T[TextKeys.Unknown], 13, P.SecondaryText);
        address.IsTextSelectionEnabled = true;
        var since = state.ThisDevice?.ConnectedSince is { } at ? T.DateAndTime(at) + " · " + T.Ago(at, now) : "–";
        yield return rows.Group(T[TextKeys.Hub],
            rows.Row(T[TextKeys.HubStatus], null, status),
            rows.Row(T[TextKeys.HubAddress], null, address),
            connected ? rows.Row(T[TextKeys.HubSince], null, Parts.Text(since, 13, brush: P.SecondaryText)) : null);

        if (state.Devices.Count > 0)
        {
            var table = new StackPanel();
            table.Children.Add(DeviceLine(T[TextKeys.ColumnDevice], T[TextKeys.ColumnRole], T[TextKeys.ColumnVersion], T[TextKeys.ColumnLastSeen], null, header: true));
            foreach (var d in state.SortedDevices)
            {
                table.Children.Add(Parts.Hairline(P));
                var seen = d.Online ? T[TextKeys.Online] : d.LastSeen is { } last ? T.Ago(last, now) : "–";
                table.Children.Add(DeviceLine(d.Name, string.Join(", ", d.Roles), d.Version ?? "–", seen, P.Device(d.Color, d.Name)));
            }
            yield return rows.Group(T[TextKeys.Devices], table);
        }

        var wakeable = state.SortedDevices.Where(d => d.Wakeable).ToList();
        if (wakeable.Count > 0)
        {
            var names = wakeable.Select(d => d.Name).ToList();
            var target = rows.Choice(T[TextKeys.DeviceToWake], [T[TextKeys.WakeTargetNone], .. names],
                S.WakeTarget is { } w && names.IndexOf(w) is var i and >= 0 ? i + 1 : 0,
                i => Change(s => s with { WakeTarget = i == 0 ? null : names[i - 1] }));
            var wakeRows = new List<FrameworkElement?> { rows.Row(T[TextKeys.DeviceToWake], null, target) };
            foreach (var d in wakeable) wakeRows.Add(AutoWake(d));
            yield return rows.Group(T[TextKeys.WakeGroup], [.. wakeRows]);
        }

        yield return rows.Group(null, ManageDevices(state));
    }

    /// <summary>Adds devices to the network and removes them. Only a device with the role admin may.</summary>
    private Row ManageDevices(NetworkState state)
    {
        var roles = state.ThisDeviceEntry?.Roles ?? [];
        var allowed = state.HubReachable && roles.Contains("admin");
        string? permit = null;
        if (!allowed && state.HubReachable && roles.Count > 0)
        {
            // The role admin goes only with client.
            permit = string.Format(T.Culture, T[TextKeys.ManageDevicesNotAllowed],
                $"pcn-hub grant {state.ThisDeviceName} {(roles.Contains("client") ? "admin" : "client,admin")}");
        }
        var add = Parts.Button(T[TextKeys.AddDevice], P);
        var remove = Parts.Button(T[TextKeys.RemoveDevice], P, quiet: true);
        add.IsEnabled = remove.IsEnabled = allowed;
        add.Click += (_, _) => Manage(async root =>
        {
            await InviteDialog.ShowAsync(Ctx, root);
            await Ctx.Model.RefreshAsync();
        });
        remove.Click += (_, _) => Manage(async root =>
        {
            // The hub's own list: it also has the members that only send jobs.
            var others = (await Ctx.Data.Api.GetDevicesAsync()).Select(d => d.Name)
                .Where(name => name != Ctx.Model.State.ThisDeviceName).Order(StringComparer.CurrentCultureIgnoreCase).ToList();
            var menu = new MenuFlyout();
            if (others.Count == 0) menu.Items.Add(new MenuFlyoutItem { Text = T[TextKeys.RemoveDeviceNone], IsEnabled = false });
            foreach (var name in others)
            {
                var item = new MenuFlyoutItem { Text = name };
                item.Click += (_, _) => Manage(_ => Remove(name, root));
                menu.Items.Add(item);
            }
            menu.ShowAt(remove);
        });
        var row = rows.Row(T[TextKeys.ManageDevices], permit, Parts.Stack(8, Orientation.Horizontal, add, remove));
        row.Detail.IsTextSelectionEnabled = true;
        row.Problem(manageProblem);
        return row;
    }

    private async Task Remove(string device, XamlRoot root)
    {
        var ask = new ContentDialog
        {
            XamlRoot = root,
            RequestedTheme = P.IsLight ? ElementTheme.Light : ElementTheme.Dark,
            Title = string.Format(T.Culture, T[TextKeys.RemoveDeviceTitle], device),
            Content = T[TextKeys.RemoveDeviceBody],
            PrimaryButtonText = T[TextKeys.RemoveDeviceConfirm],
            CloseButtonText = T[TextKeys.Cancel],
            DefaultButton = ContentDialogButton.Close,
        };
        if (await ask.ShowAsync() != ContentDialogResult.Primary) return;
        try
        {
            await Ctx.Data.Api.RemoveDeviceAsync(device);
        }
        catch (BackendException e)
        {
            manageProblem = string.Format(T.Culture, T[TextKeys.RemoveDeviceFailed], T.LoadProblem(e));
        }
        await Ctx.Model.RefreshAsync();
    }

    /// <summary>Runs what a button for managing devices does, then shows below them what went wrong.</summary>
    private async void Manage(Func<XamlRoot, Task> action)
    {
        if (XamlRoot is null) return;
        manageProblem = null;
        try
        {
            await action(XamlRoot);
        }
        catch (BackendException e)
        {
            manageProblem = T.LoadProblem(e);
        }
        catch (Exception e) when (e is not OperationCanceledException)
        {
            // Another dialog was already open, or the window went away.
            CrashLog.Write("devices", e);
        }
        Render(Ctx.Model.State, DateTimeOffset.Now);
    }

    private Grid DeviceLine(string name, string role, string version, string seen, Microsoft.UI.Xaml.Media.Brush? dot, bool header = false)
    {
        var line = Parts.Columns(Parts.Stars(1.4), Parts.Stars(1.6), Parts.Star, Parts.Stars(1.2));
        line.ColumnSpacing = 12;
        line.Padding = new Thickness(0, header ? 10 : 9, 0, header ? 8 : 9);
        var size = header ? 12 : 13;
        var brush = header ? P.TertiaryText : P.Text;
        line.Children.Add(Parts.Dotted(dot, header ? Parts.Text(name, size, FontWeights.Medium, brush) : Parts.Mono(name, size, brush)));
        line.Children.Add(Parts.Text(role, size, header ? FontWeights.Medium : null, header ? brush : P.SecondaryText).At(1));
        line.Children.Add(Parts.Text(version, size, header ? FontWeights.Medium : null, header ? brush : P.SecondaryText).At(2));
        line.Children.Add(Parts.Text(seen, size, header ? FontWeights.Medium : null, header ? brush : P.SecondaryText).At(3));
        return line;
    }

    private Row AutoWake(Device device)
    {
        Row? row = null;
        ToggleSwitch? toggle = null;
        toggle = rows.Toggle(string.Format(T.Culture, T[TextKeys.AutoWake], device.Name), device.AutoWake, async on =>
        {
            // Set from code while it is put back: ToggleSwitch raises Toggled for that too.
            if (change.IsQuiet) return;
            row!.Problem(null);
            await change.SendAsync(() => Ctx.Data.Api.SetAutoWakeAsync(device.Name, on), () => toggle!.IsOn = device.AutoWake,
                e => row.Problem(e is null ? null : T.SettingRefused(e, "auto")));
            if (!change.IsQuiet) await Ctx.Model.RefreshAsync();
        });
        row = rows.Row(string.Format(T.Culture, T[TextKeys.AutoWake], device.Name), null, toggle);
        return row;
    }

    // MARK: About

    private IEnumerable<FrameworkElement> About(NetworkState state)
    {
        var version = Assembly.GetExecutingAssembly().GetCustomAttribute<AssemblyInformationalVersionAttribute>()?.InformationalVersion ?? "–";
        // A build adds "+<commit>"; the version alone is enough here.
        version = version.Split('+')[0];
        var folder = Path.GetDirectoryName(SettingsStore.DefaultPath())!;
        var open = Parts.Button(T[TextKeys.OpenFolder], P, glyph: Glyphs.Folder);
        open.Click += (_, _) =>
        {
            try
            {
                Directory.CreateDirectory(folder);
                Process.Start(new ProcessStartInfo(folder) { UseShellExecute = true });
            }
            catch (Exception e) when (e is IOException or UnauthorizedAccessException or System.ComponentModel.Win32Exception)
            {
                // Nothing to open; the path is shown in the tooltip.
            }
        };
        ToolTipService.SetToolTip(open, folder);
        var help = new HyperlinkButton { Content = T[TextKeys.HelpDetail], NavigateUri = new Uri(AppLinks.Help), Foreground = P.Accent };
        yield return rows.Group(null,
            rows.Row(T[TextKeys.AppVersion], null, Parts.Mono(version, 13, P.SecondaryText)),
            rows.Row(T[TextKeys.AgentVersionLabel], null, Parts.Mono(state.ThisDevice?.AgentVersion ?? T[TextKeys.Unknown], 13, P.SecondaryText)),
            rows.Row(T[TextKeys.Logs], null, open),
            rows.Row(T[TextKeys.Help], null, help));
    }
}

/// <summary>Where the app points to outside itself.</summary>
internal static class AppLinks
{
    /// <summary>The documentation, next to the code it describes.</summary>
    public const string Help = "https://github.com/milhero/private-compute-network/tree/main/docs";
}
