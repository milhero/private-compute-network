using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Media;
using PCN.Core.Design;
using PCN.Core.Display;
using Windows.UI;

namespace PCN.Tray.Views;

/// <summary>
/// The colours of the window for light or dark, all taken from <see cref="Tokens"/>; no colour
/// value is written anywhere else. Each of the four that are not grey has one meaning: computes,
/// failed, out of the ordinary, done. The window is rebuilt when the mode changes.
/// </summary>
internal sealed class Palette
{
    private static readonly Dictionary<bool, Palette> Cache = [];

    private Palette(bool light)
    {
        IsLight = light;
        SolidColorBrush Pick(uint l, uint d) => new(ColorOf(light ? l : d));
        Background = Pick(Tokens.Light.Background, Tokens.Dark.Background);
        Sidebar = Pick(Tokens.Light.Sidebar, Tokens.Dark.Sidebar);
        Card = Pick(Tokens.Light.Card, Tokens.Dark.Card);
        Selection = Pick(Tokens.Light.Selection, Tokens.Dark.Selection);
        Hover = Pick(Tokens.Light.Hover, Tokens.Dark.Hover);
        Line = Pick(Tokens.Light.Line, Tokens.Dark.Line);
        Text = Pick(Tokens.Light.Text, Tokens.Dark.Text);
        SecondaryText = Pick(Tokens.Light.TextSecondary, Tokens.Dark.TextSecondary);
        Accent = Pick(Tokens.Light.Accent, Tokens.Dark.Accent);
        OnAccent = Pick(Tokens.Light.OnAccent, Tokens.Dark.OnAccent);
        Failure = Pick(Tokens.Light.Failure, Tokens.Dark.Failure);
        Attention = Pick(Tokens.Light.Attention, Tokens.Dark.Attention);
        Done = Pick(Tokens.Light.Done, Tokens.Dark.Done);
    }

    public static Palette For(ElementTheme theme)
    {
        var light = theme == ElementTheme.Light;
        lock (Cache)
        {
            if (!Cache.TryGetValue(light, out var palette)) Cache[light] = palette = new Palette(light);
            return palette;
        }
    }

    public bool IsLight { get; }
    public SolidColorBrush Background { get; }
    public SolidColorBrush Sidebar { get; }
    public SolidColorBrush Card { get; }
    public SolidColorBrush Selection { get; }
    public SolidColorBrush Hover { get; }
    public SolidColorBrush Line { get; }
    public SolidColorBrush Text { get; }
    public SolidColorBrush SecondaryText { get; }
    public SolidColorBrush Accent { get; }
    public SolidColorBrush OnAccent { get; }
    public SolidColorBrush Failure { get; }
    public SolidColorBrush Attention { get; }
    public SolidColorBrush Done { get; }
    public SolidColorBrush Clear { get; } = new(Microsoft.UI.Colors.Transparent);

    public SolidColorBrush For(Mark mark) => mark switch
    {
        Mark.Computing => Accent,
        Mark.Failed => Failure,
        Mark.Special => Attention,
        Mark.Done or Mark.Away => Done,
        _ => SecondaryText,
    };

    /// <summary>The same colour for a part of the machine in every chart: processor, graphics, memory.</summary>
    public SolidColorBrush Series(string sensor) =>
        sensor == DevicePage.Memory ? Done : sensor.StartsWith("gpu", StringComparison.Ordinal) ? Text : Accent;

    /// <summary>Two colours blended: <paramref name="amount"/> 0 gives a, 1 gives b.</summary>
    public static Color Mix(Color a, Color b, double amount)
    {
        byte M(byte x, byte y) => (byte)Math.Round(x + (y - x) * amount);
        return Color.FromArgb(255, M(a.R, b.R), M(a.G, b.G), M(a.B, b.B));
    }

    private static Color ColorOf(uint argb) => Color.FromArgb((byte)(argb >> 24), (byte)(argb >> 16), (byte)(argb >> 8), (byte)argb);
}

/// <summary>Segoe Fluent Icons code points (Segoe MDL2 Assets on Windows 10 has the same ones).</summary>
internal static class Glyphs
{
    public const string Now = "\uE9D5";
    public const string History = "\uE81C";
    public const string Statistics = "\uE9D2";
    public const string Settings = "\uE713";
    public const string Log = "\uE8A5";
    public const string Close = "\uE8BB";
    public const string Pause = "\uE769";
    public const string Play = "\uE768";
    public const string Refresh = "\uE72C";
    public const string Folder = "\uE838";
    public const string Link = "\uE71B";
    public const string Copy = "\uE8C8";
    public const string Check = "\uE73E";
    public const string Clock = "\uE823";
    public const string More = "\uE712";
    public const string Down = "\uE70D";
    public const string Left = "\uE76B";
    public const string Right = "\uE76C";
    public const string Up = "\uE70E";
}
