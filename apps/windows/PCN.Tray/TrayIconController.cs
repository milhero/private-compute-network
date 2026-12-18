using H.NotifyIcon;
using Microsoft.UI.Xaml.Controls;
using Microsoft.Win32;
using PCN.Core.Display;
using PCN.Core.State;
using PCN.Tray.Services;

namespace PCN.Tray;

/// <summary>
/// The icon in the notification area. It shows this PC's state (idle, computing, paused, not taking
/// jobs, hub unreachable, agent not running) in a variant for light or dark taskbars. A left click
/// opens the window, a right click offers Open and Quit.
/// </summary>
internal sealed class TrayIconController : IDisposable
{
    private const string PersonalizeKey = @"Software\Microsoft\Windows\CurrentVersion\Themes\Personalize";

    private readonly TaskbarIcon icon;
    private readonly Dictionary<string, System.Drawing.Icon> icons = [];
    private string? shown;

    public TrayIconController(Texts texts, Action toggle, Action open, Action quit)
    {
        var menu = new MenuFlyout();
        menu.Items.Add(new MenuFlyoutItem { Text = texts[TextKeys.Open], Command = new RelayCommand(open) });
        menu.Items.Add(new MenuFlyoutSeparator());
        menu.Items.Add(new MenuFlyoutItem { Text = texts[TextKeys.Quit], Command = new RelayCommand(quit) });

        icon = new TaskbarIcon
        {
            ToolTipText = texts[TextKeys.AppName],
            NoLeftClickDelay = true,
            LeftClickCommand = new RelayCommand(toggle),
            ContextMenuMode = ContextMenuMode.PopupMenu,
            ContextFlyout = menu,
        };
        SetIcon(TrayState.Idle);
        // Efficiency mode would slow the app down while it sits in the tray; it reports presence there.
        icon.ForceCreate(enablesEfficiencyMode: false);
    }

    public void Update(NetworkState state, Texts texts)
    {
        // Right after launch there is nothing to tell yet; "idle" is the calm default.
        SetIcon(state.Connection == ConnectionState.Starting ? TrayState.Idle : state.TrayState);
        var tip = texts.ToolTip(state);
        if (icon.ToolTipText != tip) icon.ToolTipText = tip;
    }

    /// <summary>
    /// Shows the icon for a state. The taskbar colour is read each time, so a switch between light
    /// and dark taskbars is picked up with the next update.
    /// </summary>
    private void SetIcon(TrayState state)
    {
        var name = $"{FileName(state)}-{(TaskbarIsLight() ? "light" : "dark")}";
        if (name == shown) return;
        if (!icons.TryGetValue(name, out var image))
        {
            var path = Path.Combine(AppContext.BaseDirectory, "Assets", "Tray", name + ".ico");
            if (!File.Exists(path)) return;
            // The small-icon size for the current DPI; Windows scales from the closest frame otherwise.
            var size = NativeMethods.GetSystemMetricsForDpi(NativeMethods.SmallIconWidth, NativeMethods.GetDpiForSystem());
            image = new System.Drawing.Icon(path, size > 0 ? size : 16, size > 0 ? size : 16);
            icons[name] = image;
        }
        icon.Icon = image;
        shown = name;
    }

    private static string FileName(TrayState state) => state switch
    {
        TrayState.Computing => "computing",
        TrayState.Paused => "paused",
        TrayState.Blocked => "blocked",
        TrayState.HubUnreachable => "hub-unreachable",
        TrayState.AgentNotRunning => "agent-not-running",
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

    public void Dispose()
    {
        icon.Dispose();
        foreach (var image in icons.Values) image.Dispose();
        icons.Clear();
    }
}
