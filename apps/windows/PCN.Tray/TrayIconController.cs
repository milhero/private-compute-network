using H.NotifyIcon;
using Microsoft.UI.Xaml.Controls;
using Microsoft.Win32;
using PCN.Core.Display;
using PCN.Core.Models;
using PCN.Core.State;
using PCN.Tray.Services;

namespace PCN.Tray;

/// <summary>
/// The icon in the notification area. The way in it shows this PC's state: plain when ready, blue
/// while computing, with two bars while it takes no jobs (paused, or a game), with an exclamation mark
/// when the hub or the agent cannot be reached. Each comes for light and dark taskbars.
/// </summary>
internal sealed class TrayIconController : IDisposable
{
    private const string PersonalizeKey = @"Software\Microsoft\Windows\CurrentVersion\Themes\Personalize";

    private readonly TaskbarIcon icon;
    private string? shown;
    private TrayState state = TrayState.Idle;

    private readonly Action open;
    private readonly Action<PauseMode> pause;
    private readonly Action<DateTimeOffset?, bool> extend;
    private readonly Action<string> wake;
    private readonly Action setUp;
    private readonly Action quit;
    private Texts texts;
    private PauseMode shownPause = PauseMode.Off;
    private string? shownWake;
    private bool shownSetup;
    private bool shownCanExtend;
    private DateTimeOffset? shownUntil;
    private long shownHalfHour;

    public TrayIconController(Texts texts, Action open, Action<PauseMode> pause, Action<DateTimeOffset?, bool> extend, Action<string> wake, Action setUp, Action quit)
    {
        this.texts = texts;
        this.open = open;
        this.pause = pause;
        this.extend = extend;
        this.wake = wake;
        this.setUp = setUp;
        this.quit = quit;
        icon = new TaskbarIcon
        {
            ToolTipText = texts[TextKeys.AppName],
            NoLeftClickDelay = true,
            LeftClickCommand = new RelayCommand(open),
            ContextMenuMode = ContextMenuMode.PopupMenu,
            ContextFlyout = Menu(),
        };
        SetIcon(TrayState.Idle);
        // Efficiency mode would slow the app down while it sits in the tray; it reports presence there.
        icon.ForceCreate(enablesEfficiencyMode: false);
    }

    /// <summary>
    /// Open, pause or resume this PC (pausing asks now or after the current job), let it compute on
    /// until a time, wake the device chosen in the settings while it sleeps, Quit. While this PC is in no network, there is
    /// setting it up instead of pausing.
    /// </summary>
    private MenuFlyout Menu()
    {
        var menu = new MenuFlyout();
        menu.Items.Add(new MenuFlyoutItem { Text = texts[TextKeys.Open], Command = new RelayCommand(open) });
        if (shownSetup)
        {
            menu.Items.Add(new MenuFlyoutItem { Text = texts[TextKeys.SetUp], Command = new RelayCommand(setUp) });
        }
        else if (shownPause.IsPaused())
        {
            menu.Items.Add(new MenuFlyoutItem { Text = texts[TextKeys.ResumeThisPc], Command = new RelayCommand(() => pause(PauseMode.Off)) });
        }
        else
        {
            var sub = new MenuFlyoutSubItem { Text = texts[TextKeys.PauseThisPc] };
            sub.Items.Add(new MenuFlyoutItem { Text = texts[TextKeys.PauseNow], Command = new RelayCommand(() => pause(PauseMode.Now)) });
            sub.Items.Add(new MenuFlyoutItem { Text = texts[TextKeys.PauseAfterJob], Command = new RelayCommand(() => pause(PauseMode.AfterJob)) });
            menu.Items.Add(sub);
        }
        if (!shownSetup && shownCanExtend) AddExtend(menu);
        if (shownWake is { } device)
            menu.Items.Add(new MenuFlyoutItem { Text = string.Format(texts.Culture, texts[TextKeys.WakeTitleDevice], device), Command = new RelayCommand(() => wake(device)) });
        menu.Items.Add(new MenuFlyoutSeparator());
        menu.Items.Add(new MenuFlyoutItem { Text = texts[TextKeys.Quit], Command = new RelayCommand(quit) });
        return menu;
    }

    private void AddExtend(MenuFlyout menu)
    {
        var sub = new MenuFlyoutSubItem { Text = texts[TextKeys.Extend] };
        foreach (var time in ExtensionTimes.Suggested(DateTimeOffset.Now, TimeZoneInfo.Local))
            sub.Items.Add(new MenuFlyoutItem { Text = texts.ExtensionTimeName(time), Command = new RelayCommand(() => extend(time.Until, false)) });
        sub.Items.Add(new MenuFlyoutItem { Text = texts[TextKeys.ExtendOther], Command = new RelayCommand(() => extend(null, true)) });
        menu.Items.Add(sub);
        if (shownUntil is { } until)
        {
            var end = texts[TextKeys.ExtendedEndNow] + " (" + string.Format(texts.Culture, texts[TextKeys.ExtendedShort], texts.TimeOfDay(until)) + ")";
            menu.Items.Add(new MenuFlyoutItem { Text = end, Command = new RelayCommand(() => extend(null, false)) });
        }
    }

    /// <summary>The menu in another language.</summary>
    public void SetTexts(Texts newTexts)
    {
        texts = newTexts;
        icon.ContextFlyout = Menu();
    }

    /// <param name="wakeTarget">The sleeping device the menu offers to wake, or null.</param>
    public void Update(NetworkState state, Texts texts, string? wakeTarget)
    {
        // The menu offers what fits: Resume while paused, Pause otherwise, Wake while the device
        // sleeps, and the times that still lie ahead.
        var now = DateTimeOffset.Now;
        var until = state.ThisDeviceEntry?.ExtensionAt(now)?.Until;
        var canExtend = state is { HubReachable: true, ThisDeviceEntry.RunsJobs: true };
        var halfHour = now.ToUnixTimeSeconds() / 1800;
        if (state.Paused.IsPaused() != shownPause.IsPaused() || wakeTarget != shownWake || state.OffersSetup != shownSetup
            || until != shownUntil || canExtend != shownCanExtend || halfHour != shownHalfHour)
        {
            (shownUntil, shownCanExtend, shownHalfHour) = (until, canExtend, halfHour);
            shownSetup = state.OffersSetup;
            shownPause = state.Paused;
            shownWake = wakeTarget;
            icon.ContextFlyout = Menu();
        }
        // Right after launch there is nothing to tell yet, and not being set up is no fault.
        this.state = state.Connection is ConnectionState.Starting or ConnectionState.NotConfigured ? TrayState.Idle : state.TrayState;
        SetIcon(this.state);
        var tip = texts.ToolTip(state);
        if (icon.ToolTipText != tip) icon.ToolTipText = tip;
    }

    /// <summary>
    /// Shows the icon for a state. The taskbar colour is read each time, so a switch between light
    /// and dark taskbars is picked up with the next update. TaskbarIcon disposes the icon it
    /// replaces, so every change hands it a newly loaded one; a kept icon would be disposed the
    /// next time the state comes back.
    /// </summary>
    private void SetIcon(TrayState state)
    {
        var name = $"{FileName(state)}-{(TaskbarIsLight() ? "light" : "dark")}";
        if (name == shown) return;
        var path = Path.Combine(AppContext.BaseDirectory, "Assets", "Tray", name + ".ico");
        if (!File.Exists(path)) return;
        // The small-icon size for the current DPI; Windows scales from the closest frame otherwise.
        var size = NativeMethods.GetSystemMetricsForDpi(NativeMethods.SmallIconWidth, NativeMethods.GetDpiForSystem());
        icon.Icon = new System.Drawing.Icon(path, size > 0 ? size : 16, size > 0 ? size : 16);
        shown = name;
    }

    private static string FileName(TrayState state) => state switch
    {
        TrayState.Computing => "computing",
        TrayState.Paused or TrayState.Blocked => "paused",
        TrayState.HubUnreachable or TrayState.AgentNotRunning => "error",
        _ => "idle",
    };

    /// <summary>The taskbar follows the Windows mode ("SystemUsesLightTheme"), not the app mode.</summary>
    private static bool TaskbarIsLight()
    {
        try
        {
            using var key = Registry.CurrentUser.OpenSubKey(PersonalizeKey);
            return key?.GetValue("SystemUsesLightTheme") is int value && value != 0;
        }
        catch (Exception e) when (e is System.Security.SecurityException or UnauthorizedAccessException or IOException)
        {
            return false;
        }
    }

    public void Dispose() => icon.Dispose();
}
