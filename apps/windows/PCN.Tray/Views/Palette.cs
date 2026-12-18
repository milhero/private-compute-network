using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Media;
using PCN.Core.State;
using Windows.UI;

namespace PCN.Tray.Views;

/// <summary>
/// The few colours the window uses, for light and dark: one per state, the rest neutral and
/// close to the Fluent text and fill colours. The window is rebuilt when the theme changes.
/// </summary>
internal sealed class Palette
{
    private Palette(bool light)
    {
        IsLight = light;
        SecondaryText = Brush(light ? 0x9E000000u : 0xC5FFFFFFu);
        TertiaryText = Brush(light ? 0x72000000u : 0x87FFFFFFu);
        SubtleFill = Brush(light ? 0x0C000000u : 0x15FFFFFFu);
        HoverFill = Brush(light ? 0x09000000u : 0x0FFFFFFFu);
        Divider = Brush(light ? 0x14000000u : 0x18FFFFFFu);
        Idle = SecondaryText;
        Computing = Brush(light ? 0xFF005FB8u : 0xFF60CDFFu);
        Paused = Brush(light ? 0xFF9D5D00u : 0xFFFCE100u);
        Blocked = Brush(light ? 0xFFBC5B00u : 0xFFF7A146u);
        Offline = Brush(light ? 0xFFC42B1Cu : 0xFFFF99A4u);
    }

    public static readonly Palette Light = new(light: true);
    public static readonly Palette Dark = new(light: false);

    public static Palette For(ElementTheme theme) => theme == ElementTheme.Light ? Light : Dark;

    public bool IsLight { get; }
    public SolidColorBrush SecondaryText { get; }
    public SolidColorBrush TertiaryText { get; }
    public SolidColorBrush SubtleFill { get; }
    public SolidColorBrush HoverFill { get; }
    public SolidColorBrush Divider { get; }
    public SolidColorBrush Idle { get; }
    public SolidColorBrush Computing { get; }
    public SolidColorBrush Paused { get; }
    public SolidColorBrush Blocked { get; }
    public SolidColorBrush Offline { get; }

    public SolidColorBrush For(TrayState state) => state switch
    {
        TrayState.Computing => Computing,
        TrayState.Paused => Paused,
        TrayState.Blocked => Blocked,
        TrayState.HubUnreachable or TrayState.AgentNotRunning => Offline,
        _ => Idle,
    };

    public SolidColorBrush For(DeviceActivity activity) => activity switch
    {
        DeviceActivity.Computing => Computing,
        DeviceActivity.Paused => Paused,
        DeviceActivity.Blocked => Blocked,
        DeviceActivity.Offline => Offline,
        _ => Idle,
    };

    private static SolidColorBrush Brush(uint argb) => new(Color.FromArgb(
        (byte)(argb >> 24), (byte)(argb >> 16), (byte)(argb >> 8), (byte)argb));
}

/// <summary>Segoe Fluent Icons code points (Segoe MDL2 Assets on Windows 10 has the same ones).</summary>
internal static class Glyphs
{
    public const string Laptop = "";
    public const string Desktop = "";
    public const string Cloud = "";
    public const string Checklist = "";
    public const string Wrench = "";
    public const string Video = "";
    public const string Package = "";
    public const string Power = "";
    public const string ChevronDown = "";
    public const string ChevronUp = "";

    public static string ForJobKind(string kind) => kind switch
    {
        "test" => Checklist,
        "build" => Wrench,
        "video" => Video,
        _ => Package,
    };
}
