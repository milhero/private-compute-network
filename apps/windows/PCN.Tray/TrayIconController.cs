using H.NotifyIcon;
using Microsoft.UI.Xaml.Controls;
using Microsoft.Win32;
using PCN.Core.Display;
using PCN.Core.Models;
using PCN.Core.State;
using PCN.Tray.Services;

namespace PCN.Tray;

/// <summary>
/// The icon in the notification area. Its screen shows this PC's state: empty when ready, the
/// accent color while computing, grey when paused, orange while not taking jobs (a game, say), red
/// when the hub or the agent cannot be reached. Each comes for light and dark taskbars.
/// </summary>
internal sealed class TrayIconController : IDisposable
{
    private const string PersonalizeKey = @"Software\Microsoft\Windows\CurrentVersion\Themes\Personalize";

    private readonly TaskbarIcon icon;
    private string? shown;
    private TrayState state = TrayState.Idle;

    /// <summary>The accent color name the computing icon uses; see Tokens.AccentNames.</summary>
    public string Accent { get; set; } = "blue";

    private readonly Action open;
    private readonly Action<PauseMode> pause;
    private readonly Action<string> wake;
    private readonly Action setUp;
    private readonly Action quit;
    private Texts texts;
    private PauseMode shownPause = PauseMode.Off;
    private string? shownWake;
    private bool shownSetup;

    public TrayIconController(Texts texts, Action open, Action<PauseMode> pause, Action<string> wake, Action setUp, Action quit)
    {
        this.texts = texts;
        this.open = open;
        this.pause = pause;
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
    /// Open, pause or resume this PC (pausing asks now or after the current job), wake the device
    /// chosen in the settings while it sleeps, Quit. While this PC is in no network, there is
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
        if (shownWake is { } device)
            menu.Items.Add(new MenuFlyoutItem { Text = string.Format(texts.Culture, texts[TextKeys.WakeTitleDevice], device), Command = new RelayCommand(() => wake(device)) });
        menu.Items.Add(new MenuFlyoutSeparator());
        menu.Items.Add(new MenuFlyoutItem { Text = texts[TextKeys.Quit], Command = new RelayCommand(quit) });
        return menu;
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
        // The menu offers what fits: Resume while paused, Pause otherwise, and Wake while the device sleeps.
        if (state.Paused.IsPaused() != shownPause.IsPaused() || wakeTarget != shownWake || state.OffersSetup != shownSetup)
        {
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
        var name = $"{FileName(state, Accent)}-{(TaskbarIsLight() ? "light" : "dark")}";
        if (name == shown) return;
        var path = Path.Combine(AppContext.BaseDirectory, "Assets", "Tray", name + ".ico");
        if (!File.Exists(path)) return;
        // The small-icon size for the current DPI; Windows scales from the closest frame otherwise.
        var size = NativeMethods.GetSystemMetricsForDpi(NativeMethods.SmallIconWidth, NativeMethods.GetDpiForSystem());
        icon.Icon = new System.Drawing.Icon(path, size > 0 ? size : 16, size > 0 ? size : 16);
        shown = name;
    }

    private static string FileName(TrayState state, string accent) => state switch
    {
        TrayState.Computing => $"computing-{accent}",
        TrayState.Paused => "paused",
        TrayState.Blocked => "blocked",
        TrayState.HubUnreachable or TrayState.AgentNotRunning => "error",
        _ => "idle",
    };

    /// <summary>Shows the current state again, e.g. after the accent color changed.</summary>
    public void Refresh() => SetIcon(state);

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
