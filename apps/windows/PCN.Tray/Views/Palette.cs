using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Media;
using PCN.Core.Design;
using PCN.Core.Display;
using PCN.Core.Models;
using PCN.Core.State;
using Windows.UI;

namespace PCN.Tray.Views;

/// <summary>
/// The colours of the window for light or dark and one accent, all taken from
/// <see cref="Tokens"/>; no colour value is written anywhere else. The window is rebuilt when
/// the mode or the accent changes.
/// </summary>
internal sealed class Palette
{
    private readonly IReadOnlyDictionary<string, uint> devices;

    private Palette(bool light, string accent)
    {
        IsLight = light;
        uint Pick(uint l, uint d) => light ? l : d;
        Background = Brush(Pick(Tokens.Light.Background, Tokens.Dark.Background));
        Sidebar = Brush(Pick(Tokens.Light.Sidebar, Tokens.Dark.Sidebar));
        Card = Brush(Pick(Tokens.Light.Card, Tokens.Dark.Card));
        Selection = Brush(Pick(Tokens.Light.Selection, Tokens.Dark.Selection));
        Hover = Brush(Pick(Tokens.Light.Hover, Tokens.Dark.Hover));
        Line = Brush(Pick(Tokens.Light.Line, Tokens.Dark.Line));
        Text = Brush(Pick(Tokens.Light.Text, Tokens.Dark.Text));
        SecondaryText = Brush(Pick(Tokens.Light.TextSecondary, Tokens.Dark.TextSecondary));
        TertiaryText = Brush(Pick(Tokens.Light.TextTertiary, Tokens.Dark.TextTertiary));
        Success = Brush(Pick(Tokens.Light.Success, Tokens.Dark.Success));
        Failure = Brush(Pick(Tokens.Light.Failure, Tokens.Dark.Failure));
        Waiting = Brush(Pick(Tokens.Light.Waiting, Tokens.Dark.Waiting));
        Paused = Brush(Pick(Tokens.Light.Paused, Tokens.Dark.Paused));
        var accents = light ? Tokens.Light.Accents : Tokens.Dark.Accents;
        AccentName = accents.ContainsKey(accent) ? accent : "blue";
        AccentColor = ColorOf(accents[AccentName]);
        Accent = new SolidColorBrush(AccentColor);
        // Yellow and the light graphite need dark text to stay readable.
        OnAccent = new SolidColorBrush(Luminance(AccentColor) > 0.6 ? Microsoft.UI.Colors.Black : Microsoft.UI.Colors.White);
        devices = light ? Tokens.Light.Devices : Tokens.Dark.Devices;
    }

    private static readonly Dictionary<(bool, string), Palette> Cache = [];

    public static Palette For(ElementTheme theme, string accent)
    {
        var key = (theme == ElementTheme.Light, accent);
        lock (Cache)
        {
            if (!Cache.TryGetValue(key, out var palette)) Cache[key] = palette = new Palette(key.Item1, accent);
            return palette;
        }
    }

    /// <summary>An accent colour as this mode shows it, for the swatches in the settings.</summary>
    public SolidColorBrush AccentOf(string name)
    {
        var accents = IsLight ? Tokens.Light.Accents : Tokens.Dark.Accents;
        return Brush(accents.TryGetValue(name, out var argb) ? argb : accents["blue"]);
    }

    public bool IsLight { get; }
    public string AccentName { get; }
    public Color AccentColor { get; }
    public SolidColorBrush Background { get; }
    public SolidColorBrush Sidebar { get; }
    public SolidColorBrush Card { get; }
    public SolidColorBrush Selection { get; }
    public SolidColorBrush Hover { get; }
    public SolidColorBrush Line { get; }
    public SolidColorBrush Text { get; }
    public SolidColorBrush SecondaryText { get; }
    public SolidColorBrush TertiaryText { get; }
    public SolidColorBrush Success { get; }
    public SolidColorBrush Failure { get; }
    public SolidColorBrush Waiting { get; }
    public SolidColorBrush Paused { get; }
    public SolidColorBrush Accent { get; }
    public SolidColorBrush OnAccent { get; }
    public SolidColorBrush Clear { get; } = new(Microsoft.UI.Colors.Transparent);

    /// <summary>
    /// A device's colour by the name the hub gave it. Before it gave one, a colour from the same
    /// palette chosen by the device name, so the device looks the same on every start.
    /// </summary>
    public SolidColorBrush Device(string? colorName, string device)
    {
        if (colorName is not null && devices.ContainsKey(colorName)) Seen[device] = colorName;
        // While the hub is away its colours are not at hand; the last one seen stays.
        else colorName = Seen.TryGetValue(device, out var seen) ? seen : StableDeviceColor(device);
        return Brush(devices[colorName]);
    }

    /// <summary>The same colour for a part of the machine in every chart: processor, graphics, memory.</summary>
    public SolidColorBrush Series(string sensor) =>
        Brush(devices[sensor == DevicePage.Memory ? "teal" : sensor.StartsWith("gpu", StringComparison.Ordinal) ? "purple" : "blue"]);

    /// <summary>The colours the hub gave, kept for the app's run so a short loss of the hub changes nothing.</summary>
    private static readonly System.Collections.Concurrent.ConcurrentDictionary<string, string> Seen = new();

    /// <summary>The colour a device without one of its own is drawn in, the same on every start.</summary>
    public static string StableDeviceColor(string device) =>
        Tokens.DeviceNames[device.Aggregate(0, (acc, c) => acc + c) % Tokens.DeviceNames.Count];

    public SolidColorBrush For(DeviceShow show) => show switch
    {
        DeviceShow.Computing => Accent,
        DeviceShow.Ready => Success,
        DeviceShow.Blocked => Waiting,
        DeviceShow.Offline => Failure,
        _ => Paused,
    };

    public SolidColorBrush For(JobState state) => state switch
    {
        JobState.Succeeded => Success,
        JobState.Failed or JobState.TimedOut or JobState.Lost => Failure,
        JobState.Queued => Waiting,
        JobState.Running or JobState.Assigned => Accent,
        _ => Paused,
    };

    public SolidColorBrush For(TrayState state) => state switch
    {
        TrayState.Computing => Accent,
        TrayState.Paused => Paused,
        TrayState.Blocked => Waiting,
        TrayState.HubUnreachable or TrayState.AgentNotRunning => Failure,
        _ => Success,
    };

    /// <summary>Two colours blended: <paramref name="amount"/> 0 gives a, 1 gives b.</summary>
    public static Color Mix(Color a, Color b, double amount)
    {
        byte M(byte x, byte y) => (byte)Math.Round(x + (y - x) * amount);
        return Color.FromArgb(255, M(a.R, b.R), M(a.G, b.G), M(a.B, b.B));
    }

    public static Color ColorOf(uint argb) => Color.FromArgb((byte)(argb >> 24), (byte)(argb >> 16), (byte)(argb >> 8), (byte)argb);

    private static SolidColorBrush Brush(uint argb) => new(ColorOf(argb));

    private static double Luminance(Color c) => (0.2126 * c.R + 0.7152 * c.G + 0.0722 * c.B) / 255;
}

/// <summary>Segoe Fluent Icons code points (Segoe MDL2 Assets on Windows 10 has the same ones).</summary>
internal static class Glyphs
{
    public const string Home = "\uE80F";
    public const string Jobs = "\uE9D5";
    public const string History = "\uE81C";
    public const string Projects = "\uE8B7";
    public const string Statistics = "\uE9D2";
    public const string Settings = "\uE713";
    public const string Log = "\uE8A5";
    public const string Cancel = "\uE711";
    public const string Close = "\uE8BB";
    public const string Pause = "\uE769";
    public const string Play = "\uE768";
    public const string Refresh = "\uE72C";
    public const string Folder = "\uE838";
    public const string Link = "\uE71B";
    public const string Copy = "\uE8C8";
    public const string Check = "\uE73E";
    public const string Down = "\uE70D";
    public const string Left = "\uE76B";
    public const string Right = "\uE76C";
    public const string Offline = "\uF384";
    public const string Up = "\uE70E";
}
