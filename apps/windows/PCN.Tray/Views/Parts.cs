using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using Microsoft.UI.Xaml.Shapes;
using PCN.Core.State;
using Windows.UI.Text;

namespace PCN.Tray.Views;

/// <summary>Shared measurements, so every section lines up on the same grid.</summary>
internal static class Metrics
{
    public const double Width = 360;
    public const double Inset = 16;
    public const double IconSize = 32;
}

/// <summary>Small builders for the pieces every section uses.</summary>
internal static class Parts
{
    public static TextBlock Text(string text = "", double size = 14, FontWeight? weight = null, Brush? brush = null)
    {
        var block = new TextBlock
        {
            Text = text,
            FontSize = size,
            FontWeight = weight ?? FontWeights.Normal,
            TextTrimming = TextTrimming.CharacterEllipsis,
            TextWrapping = TextWrapping.NoWrap,
            MaxLines = 1,
            VerticalAlignment = VerticalAlignment.Center,
        };
        if (brush is not null) block.Foreground = brush;
        return block;
    }

    /// <summary>A text that may wrap, for hints and calm explanations.</summary>
    public static TextBlock Wrapping(string text, double size, Brush brush) => new()
    {
        Text = text,
        FontSize = size,
        Foreground = brush,
        TextWrapping = TextWrapping.WrapWholeWords,
    };

    public static FontIcon Glyph(string glyph, double size, Brush? brush = null)
    {
        var icon = new FontIcon { Glyph = glyph, FontSize = size };
        if (brush is not null) icon.Foreground = brush;
        return icon;
    }

    /// <summary>A round, neutral icon in front of a row, like the device icons in the Bluetooth settings.</summary>
    public static Border Badge(FontIcon icon, Palette palette) => new()
    {
        Width = Metrics.IconSize,
        Height = Metrics.IconSize,
        CornerRadius = new CornerRadius(Metrics.IconSize / 2),
        Background = palette.SubtleFill,
        Child = icon,
        VerticalAlignment = VerticalAlignment.Center,
    };

    public static Ellipse Dot(Brush brush, double size = 8) => new()
    {
        Width = size,
        Height = size,
        Fill = brush,
        VerticalAlignment = VerticalAlignment.Center,
        Margin = new Thickness(0, 1, 6, 0),
    };

    public static Border Divider(Palette palette) => new()
    {
        Height = 1,
        Background = palette.Divider,
        Margin = new Thickness(Metrics.Inset, 6, Metrics.Inset, 6),
    };

    /// <summary>A small rounded label after a name, e.g. "This PC".</summary>
    public static Border Pill(string text, Palette palette) => new()
    {
        CornerRadius = new CornerRadius(8),
        Background = palette.SubtleFill,
        Padding = new Thickness(7, 1, 7, 2),
        Margin = new Thickness(8, 0, 0, 0),
        VerticalAlignment = VerticalAlignment.Center,
        Child = Text(text, 11, FontWeights.SemiBold, palette.SecondaryText),
    };

    /// <summary>
    /// An on/off switch without the On/Off words, flush with the right edge like the texts above it.
    /// The template keeps a 12 px gap after the switch for those words; the negative margin takes it back.
    /// </summary>
    public static ToggleSwitch Switch(string name)
    {
        var toggle = new ToggleSwitch
        {
            OnContent = null,
            OffContent = null,
            MinWidth = 0,
            HorizontalAlignment = HorizontalAlignment.Right,
            VerticalAlignment = VerticalAlignment.Center,
            Margin = new Thickness(0, 0, -12, 0),
        };
        Microsoft.UI.Xaml.Automation.AutomationProperties.SetName(toggle, name);
        return toggle;
    }

    /// <summary>A small, semibold section title with optional trailing detail.</summary>
    public static SectionHeader Header(string title, Palette palette) => new(title, palette);

    public static Grid Columns(params GridLength[] widths)
    {
        var grid = new Grid();
        foreach (var width in widths) grid.ColumnDefinitions.Add(new ColumnDefinition { Width = width });
        return grid;
    }

    public static T At<T>(this T element, int column, int row = 0) where T : FrameworkElement
    {
        Grid.SetColumn(element, column);
        Grid.SetRow(element, row);
        return element;
    }

    public static readonly GridLength Auto = GridLength.Auto;
    public static readonly GridLength Star = new(1, GridUnitType.Star);
}

internal sealed class SectionHeader : Grid
{
    private readonly TextBlock detail;

    public SectionHeader(string title, Palette palette)
    {
        ColumnDefinitions.Add(new ColumnDefinition { Width = Parts.Star });
        ColumnDefinitions.Add(new ColumnDefinition { Width = Parts.Auto });
        Margin = new Thickness(Metrics.Inset, 10, Metrics.Inset, 4);
        Children.Add(Parts.Text(title, 12, FontWeights.SemiBold, palette.SecondaryText));
        detail = Parts.Text("", 12, brush: palette.TertiaryText).At(1);
        Children.Add(detail);
    }

    public string Detail
    {
        set => detail.Text = value;
    }
}

/// <summary>
/// A list row: round icon, a title with an optional label, a detail line with an optional coloured
/// dot, and two trailing lines on the right (or a small load bar). An optional dim note below spans
/// the width next to the icon.
/// </summary>
internal sealed class ListRow : Grid
{
    private readonly FontIcon icon;
    private readonly Border badge;
    private readonly TextBlock title;
    private readonly StackPanel titleLine;
    private readonly Ellipse dot;
    private readonly TextBlock detail;
    private readonly TextBlock trailingTop;
    private readonly TextBlock trailingBottom;
    private readonly ProgressBar load;
    private readonly TextBlock note;
    private Border? pill;
    private readonly Palette palette;

    public ListRow(Palette palette)
    {
        this.palette = palette;
        Padding = new Thickness(Metrics.Inset, 4, Metrics.Inset, 4);
        ColumnSpacing = 12;
        ColumnDefinitions.Add(new ColumnDefinition { Width = Parts.Auto });
        ColumnDefinitions.Add(new ColumnDefinition { Width = Parts.Star });
        ColumnDefinitions.Add(new ColumnDefinition { Width = Parts.Auto });
        RowDefinitions.Add(new RowDefinition { Height = Parts.Auto });
        RowDefinitions.Add(new RowDefinition { Height = Parts.Auto });

        icon = Parts.Glyph("", 16, palette.SecondaryText);
        badge = Parts.Badge(icon, palette).At(0);

        title = Parts.Text();
        titleLine = new StackPanel { Orientation = Orientation.Horizontal };
        titleLine.Children.Add(title);

        dot = Parts.Dot(palette.Idle);
        detail = Parts.Text("", 12, brush: palette.SecondaryText);
        var detailLine = new StackPanel { Orientation = Orientation.Horizontal };
        detailLine.Children.Add(dot);
        detailLine.Children.Add(detail);

        var text = new StackPanel { VerticalAlignment = VerticalAlignment.Center, Spacing = 1 }.At(1);
        text.Children.Add(titleLine);
        text.Children.Add(detailLine);

        trailingTop = Parts.Text("", 14, FontWeights.SemiBold);
        trailingTop.HorizontalAlignment = HorizontalAlignment.Right;
        trailingBottom = Parts.Text("", 12, brush: palette.SecondaryText);
        trailingBottom.HorizontalAlignment = HorizontalAlignment.Right;
        load = new ProgressBar
        {
            Width = 48,
            Minimum = 0,
            Maximum = 100,
            HorizontalAlignment = HorizontalAlignment.Right,
            Margin = new Thickness(0, 6, 0, 0),
        };
        var trailing = new StackPanel { VerticalAlignment = VerticalAlignment.Center, Spacing = 1 }.At(2);
        trailing.Children.Add(trailingTop);
        trailing.Children.Add(trailingBottom);
        trailing.Children.Add(load);

        // Under the title and the trailing lines, so a long note has the whole width next to the icon.
        note = Parts.Text("", 12, brush: palette.TertiaryText).At(1, row: 1);
        note.TextWrapping = TextWrapping.WrapWholeWords;
        note.MaxLines = 2;
        note.Margin = new Thickness(0, 1, 0, 0);
        note.Visibility = Visibility.Collapsed;
        Grid.SetColumnSpan(note, 2);

        Children.Add(badge);
        Children.Add(text);
        Children.Add(trailing);
        Children.Add(note);
    }

    public void SetIcon(string glyph, Brush? tint = null, bool dimmed = false)
    {
        icon.Glyph = glyph;
        icon.Foreground = tint ?? palette.SecondaryText;
        badge.Opacity = dimmed ? 0.55 : 1;
    }

    public void SetTitle(string text, string? label = null)
    {
        title.Text = text;
        if (label is null)
        {
            if (pill is not null) titleLine.Children.Remove(pill);
            pill = null;
        }
        else if (pill is null)
        {
            pill = Parts.Pill(label, palette);
            titleLine.Children.Add(pill);
        }
    }

    public void SetDetail(string text, Brush? dotColor = null)
    {
        detail.Text = text;
        dot.Visibility = dotColor is null ? Visibility.Collapsed : Visibility.Visible;
        if (dotColor is not null) dot.Fill = dotColor;
    }

    public void SetTrailing(string? top, string? bottom, Brush? bottomBrush = null)
    {
        trailingTop.Text = top ?? "";
        trailingTop.Visibility = top is null ? Visibility.Collapsed : Visibility.Visible;
        trailingBottom.Text = bottom ?? "";
        trailingBottom.Visibility = bottom is null ? Visibility.Collapsed : Visibility.Visible;
        trailingBottom.Foreground = bottomBrush ?? palette.SecondaryText;
    }

    /// <summary>Shows a dim note under the row, with an optional tooltip, or hides it.</summary>
    public void SetNote(string? text, string? toolTip = null)
    {
        note.Text = text ?? "";
        note.Visibility = text is null ? Visibility.Collapsed : Visibility.Visible;
        ToolTipService.SetToolTip(note, text is null ? null : toolTip);
    }

    /// <summary>Shows a small load bar under the top trailing text, or hides it.</summary>
    public void SetLoad(double? percent, Brush? color = null)
    {
        load.Visibility = percent is null ? Visibility.Collapsed : Visibility.Visible;
        if (percent is { } value)
        {
            load.Value = Math.Clamp(value, 0, 100);
            if (color is not null) load.Foreground = color;
        }
    }
}

/// <summary>
/// The state symbol of the header, drawn with the same shapes as the tray icon (see
/// tools/make-icons.cs): three connected nodes, a pause sign, a no-entry sign, a crossed-out
/// network, or a dashed circle.
/// </summary>
internal static class StateMark
{
    private static readonly (double X, double Y)[] Nodes = [(8, 3.2), (3.2, 12.4), (12.8, 12.4)];

    public static FrameworkElement Create(TrayState state, Palette palette, double size)
    {
        var color = palette.For(state);
        var canvas = new Canvas { Width = 16, Height = 16 };
        switch (state)
        {
            case TrayState.Paused:
                canvas.Children.Add(Bar(4.4, 3, 2.6, 10, color));
                canvas.Children.Add(Bar(9, 3, 2.6, 10, color));
                break;
            case TrayState.Blocked:
                canvas.Children.Add(Ring(8, 8, 5.8, 1.6, color));
                canvas.Children.Add(Stroke(4.9, 8, 11.1, 8, 1.8, color));
                break;
            case TrayState.AgentNotRunning:
                var ring = Ring(8, 8, 5.6, 1.6, color);
                ring.StrokeDashArray = [1.6, 1.4];
                canvas.Children.Add(ring);
                break;
            case TrayState.HubUnreachable:
                AddNetwork(canvas, palette.Idle, 0.6);
                canvas.Children.Add(Stroke(2.2, 2.2, 13.8, 13.8, 1.6, color));
                break;
            default:
                AddNetwork(canvas, color, 1);
                break;
        }
        return new Viewbox { Width = size, Height = size, Child = canvas };
    }

    private static void AddNetwork(Canvas canvas, Brush color, double opacity)
    {
        for (var i = 0; i < Nodes.Length; i++)
        {
            var (ax, ay) = Nodes[i];
            var (bx, by) = Nodes[(i + 1) % Nodes.Length];
            var edge = Stroke(ax, ay, bx, by, 1.1, color);
            edge.Opacity = opacity;
            canvas.Children.Add(edge);
        }
        foreach (var (x, y) in Nodes)
        {
            var node = new Ellipse { Width = 4.4, Height = 4.4, Fill = color, Opacity = opacity };
            Canvas.SetLeft(node, x - 2.2);
            Canvas.SetTop(node, y - 2.2);
            canvas.Children.Add(node);
        }
    }

    private static Line Stroke(double x1, double y1, double x2, double y2, double width, Brush color) => new()
    {
        X1 = x1,
        Y1 = y1,
        X2 = x2,
        Y2 = y2,
        Stroke = color,
        StrokeThickness = width,
        StrokeStartLineCap = PenLineCap.Round,
        StrokeEndLineCap = PenLineCap.Round,
    };

    private static Rectangle Bar(double x, double y, double width, double height, Brush color)
    {
        var bar = new Rectangle { Width = width, Height = height, RadiusX = 1, RadiusY = 1, Fill = color };
        Canvas.SetLeft(bar, x);
        Canvas.SetTop(bar, y);
        return bar;
    }

    private static Ellipse Ring(double cx, double cy, double radius, double width, Brush color)
    {
        var ring = new Ellipse
        {
            Width = radius * 2,
            Height = radius * 2,
            Stroke = color,
            StrokeThickness = width,
        };
        Canvas.SetLeft(ring, cx - radius);
        Canvas.SetTop(ring, cy - radius);
        return ring;
    }
}
