using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Documents;
using Microsoft.UI.Xaml.Media;
using Microsoft.UI.Xaml.Shapes;
using PCN.Core.Design;
using PCN.Core.Display;
using Windows.UI.Text;

namespace PCN.Tray.Views;

/// <summary>Measurements of the window, from the design tokens where they have one.</summary>
internal static class Ui
{
    /// <summary>The font scale from the settings (small, normal, large); set before each build.</summary>
    public static double Scale { get; set; } = 1;

    public const double TitleHeight = 48;
    public const double SidebarWidth = 244;
    public const double PagePadding = 28;
    public const double Gap = Tokens.Space.Large;
    public const double LogWidth = 440;
    public static readonly FontFamily Mono = new("Cascadia Mono, Consolas, Courier New");
}

/// <summary>Small builders for the pieces every page uses.</summary>
internal static class Parts
{
    public static TextBlock Text(string text = "", double size = Tokens.FontSize.Body, FontWeight? weight = null, Brush? brush = null)
    {
        var block = new TextBlock
        {
            Text = text,
            FontSize = size * Ui.Scale,
            FontWeight = weight ?? FontWeights.Normal,
            TextTrimming = TextTrimming.CharacterEllipsis,
            TextWrapping = TextWrapping.NoWrap,
            MaxLines = 1,
            VerticalAlignment = VerticalAlignment.Center,
        };
        // Figures line up in columns and do not jump while a clock runs.
        Typography.SetNumeralAlignment(block, FontNumeralAlignment.Tabular);
        if (brush is not null) block.Foreground = brush;
        // A shortened text shows in full when pointed at, unless it already has a tooltip of its own.
        block.IsTextTrimmedChanged += (sender, _) =>
        {
            var current = ToolTipService.GetToolTip(sender) as string;
            if (sender.IsTextTrimmed) { if (current is null) ToolTipService.SetToolTip(sender, sender.Text); }
            else if (current == sender.Text) ToolTipService.SetToolTip(sender, null);
        };
        return block;
    }

    /// <summary>Names of jobs, devices and projects are set in the system's monospaced font.</summary>
    public static TextBlock Mono(string text = "", double size = 12.5, Brush? brush = null, FontWeight? weight = null)
    {
        var block = Text(text, size, weight, brush);
        block.FontFamily = Ui.Mono;
        return block;
    }

    /// <summary>A text that may wrap, for hints and explanations.</summary>
    public static TextBlock Wrapping(string text, double size, Brush brush)
    {
        var block = Text(text, size, brush: brush);
        block.TextWrapping = TextWrapping.WrapWholeWords;
        block.MaxLines = 0;
        block.TextTrimming = TextTrimming.None;
        return block;
    }

    /// <summary>The small grey title above a group, e.g. "Devices".</summary>
    public static TextBlock Caption(string text, Palette palette) =>
        Text(text, 12, FontWeights.Medium, palette.TertiaryText);

    public static FontIcon Glyph(string glyph, double size, Brush? brush = null)
    {
        var icon = new FontIcon { Glyph = glyph, FontSize = size * Ui.Scale, FontFamily = new FontFamily("Segoe Fluent Icons, Segoe MDL2 Assets") };
        if (brush is not null) icon.Foreground = brush;
        return icon;
    }

    public static Ellipse Dot(Brush brush, double size = 7) => new()
    {
        Width = size,
        Height = size,
        Fill = brush,
        VerticalAlignment = VerticalAlignment.Center,
    };

    public static Border Hairline(Palette palette) => new() { Height = 1, Background = palette.Line };

    /// <summary>A card: the raised surface with rounded corners, no border, no shadow.</summary>
    public static Border Card(Palette palette, UIElement? child = null, Thickness? padding = null) => new()
    {
        Background = palette.Card,
        CornerRadius = new CornerRadius(Tokens.Radius.Card),
        Padding = padding ?? new Thickness(18, 16, 18, 16),
        Child = child,
    };

    /// <summary>A button in the design's shape. The accent one is the main action of its group.</summary>
    public static Button Button(string text, Palette palette, bool accent = false, string? glyph = null, bool quiet = false)
    {
        var content = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 7 };
        var foreground = accent ? palette.OnAccent : quiet ? palette.SecondaryText : palette.Text;
        if (glyph is not null) content.Children.Add(Glyph(glyph, 12, foreground));
        content.Children.Add(Text(text, 13, FontWeights.Medium, foreground));
        var button = new Button
        {
            Content = content,
            Padding = new Thickness(13, 0, 13, 0),
            Height = 32 * Ui.Scale,
            CornerRadius = new CornerRadius(Tokens.Radius.Control),
            BorderThickness = new Thickness(0),
            VerticalAlignment = VerticalAlignment.Center,
        };
        if (accent) Paint(button, palette.Accent, palette.Accent, palette.Accent, foreground, hoverOpacity: true);
        else if (quiet) Paint(button, palette.Clear, palette.Hover, palette.Selection, foreground);
        else Paint(button, palette.Selection, palette.Hover, palette.Line, foreground);
        AutomationProperties.SetName(button, text);
        // The colours above are set by hand, so a button that cannot be used fades instead.
        button.RegisterPropertyChangedCallback(Control.IsEnabledProperty, (_, _) => content.Opacity = button.IsEnabled ? 1 : 0.4);
        return button;
    }

    /// <summary>A flat button whose content is a layout, e.g. a list row; it highlights under the pointer.</summary>
    public static Button RowButton(UIElement content, string name, Palette palette, Thickness? padding = null)
    {
        var button = new Button
        {
            Content = content,
            HorizontalAlignment = HorizontalAlignment.Stretch,
            HorizontalContentAlignment = HorizontalAlignment.Stretch,
            BorderThickness = new Thickness(0),
            Padding = padding ?? new Thickness(10, 6, 10, 6),
            CornerRadius = new CornerRadius(7),
        };
        Paint(button, palette.Clear, palette.Hover, palette.Selection, palette.Text);
        AutomationProperties.SetName(button, name);
        return button;
    }

    /// <summary>Sets the lightweight styling resources of a button; must happen before it is shown.</summary>
    public static void Paint(Button button, Brush normal, Brush hover, Brush pressed, Brush foreground, bool hoverOpacity = false)
    {
        var r = button.Resources;
        r["ButtonBackground"] = normal;
        r["ButtonBackgroundPointerOver"] = hover;
        r["ButtonBackgroundPressed"] = pressed;
        r["ButtonBackgroundDisabled"] = normal;
        foreach (var key in new[] { "ButtonForeground", "ButtonForegroundPointerOver", "ButtonForegroundPressed" }) r[key] = foreground;
        foreach (var key in new[] { "ButtonBorderBrush", "ButtonBorderBrushPointerOver", "ButtonBorderBrushPressed", "ButtonBorderBrushDisabled" })
            r[key] = new SolidColorBrush(Microsoft.UI.Colors.Transparent);
        if (hoverOpacity)
        {
            button.PointerEntered += (_, _) => button.Opacity = 0.88;
            button.PointerExited += (_, _) => button.Opacity = 1;
        }
    }

    /// <summary>
    /// An on/off switch without the On/Off words, flush with the right edge. The template keeps a
    /// 12 px gap after the switch for those words; the negative margin takes it back.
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
        AutomationProperties.SetName(toggle, name);
        return toggle;
    }

    /// <summary>A coloured dot before a text that may be shortened, such as a long device name.</summary>
    public static Grid Dotted(Brush? dot, TextBlock text, double spacing = 8)
    {
        var grid = Columns(Auto, Star);
        grid.ColumnSpacing = dot is null ? 0 : spacing;
        if (dot is not null) grid.Children.Add(Dot(dot));
        grid.Children.Add(text.At(1));
        return grid;
    }

    public static Grid Columns(params GridLength[] widths)
    {
        var grid = new Grid();
        foreach (var width in widths) grid.ColumnDefinitions.Add(new ColumnDefinition { Width = width });
        return grid;
    }

    public static Grid Rows(params GridLength[] heights)
    {
        var grid = new Grid();
        foreach (var height in heights) grid.RowDefinitions.Add(new RowDefinition { Height = height });
        return grid;
    }

    public static T At<T>(this T element, int column, int row = 0) where T : FrameworkElement
    {
        Grid.SetColumn(element, column);
        Grid.SetRow(element, row);
        return element;
    }

    public static T Span<T>(this T element, int columns) where T : FrameworkElement
    {
        Grid.SetColumnSpan(element, columns);
        return element;
    }

    public static StackPanel Stack(double spacing = 0, Orientation orientation = Orientation.Vertical, params UIElement[] children)
    {
        var panel = new StackPanel { Spacing = spacing, Orientation = orientation };
        foreach (var child in children) panel.Children.Add(child);
        return panel;
    }

    public static GridLength Px(double value) => new(value, GridUnitType.Pixel);
    public static GridLength Stars(double value) => new(value, GridUnitType.Star);
    public static readonly GridLength Auto = GridLength.Auto;
    public static readonly GridLength Star = new(1, GridUnitType.Star);
}

/// <summary>A segmented choice, e.g. Today, Week, Month: the chosen one is raised.</summary>
internal sealed class Segmented : Grid
{
    private readonly List<Button> buttons = [];
    private readonly Palette palette;
    private int selected;

    public Segmented(Palette palette, string name, params string[] options)
    {
        this.palette = palette;
        // A Grid, not a Border: WinUI's Border is sealed.
        Background = palette.Card;
        CornerRadius = new CornerRadius(Tokens.Radius.Control);
        Padding = new Thickness(2);
        VerticalAlignment = VerticalAlignment.Center;
        var row = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 2 };
        for (var i = 0; i < options.Length; i++)
        {
            var index = i;
            var button = new Button
            {
                Content = Parts.Text(options[i], 12.5),
                Padding = new Thickness(12, 3, 12, 4),
                CornerRadius = new CornerRadius(6),
                BorderThickness = new Thickness(0),
            };
            Parts.Paint(button, palette.Clear, palette.Hover, palette.Selection, palette.SecondaryText);
            button.Click += (_, _) => Select(index, raise: true);
            buttons.Add(button);
            row.Children.Add(button);
        }
        Children.Add(row);
        AutomationProperties.SetName(this, name);
        Select(0, raise: false);
    }

    public int Selected => selected;

    public event EventHandler<int>? SelectionChanged;

    public void Select(int index, bool raise)
    {
        selected = index;
        for (var i = 0; i < buttons.Count; i++)
        {
            var on = i == index;
            var button = buttons[i];
            if (button.Content is TextBlock label) label.Foreground = on ? palette.Text : palette.SecondaryText;
            // The styling resources are read once; the chosen one carries its own background instead.
            button.Background = on ? palette.Selection : palette.Clear;
            AutomationProperties.SetItemStatus(button, on ? "selected" : "");
        }
        if (raise) SelectionChanged?.Invoke(this, index);
    }
}

/// <summary>
/// A name and a quieter detail side by side, such as a job and its project. When both do not fit,
/// the detail keeps up to a third of the width and both end in an ellipsis instead of being cut off.
/// </summary>
internal sealed class NameLine : Panel
{
    private double first, second;

    public NameLine(UIElement name, UIElement? detail = null, double spacing = 8)
    {
        Spacing = spacing;
        Children.Add(name);
        if (detail is not null) Children.Add(detail);
    }

    public double Spacing { get; }

    protected override Windows.Foundation.Size MeasureOverride(Windows.Foundation.Size available)
    {
        var free = new Windows.Foundation.Size(double.PositiveInfinity, available.Height);
        foreach (var child in Children) child.Measure(free);
        var name = Children[0].DesiredSize.Width;
        var detail = Children.Count > 1 ? Children[1].DesiredSize.Width : 0;
        (first, second) = NameSplit.Of(available.Width, name, detail, Spacing);
        Children[0].Measure(new Windows.Foundation.Size(first, available.Height));
        if (Children.Count > 1) Children[1].Measure(new Windows.Foundation.Size(second, available.Height));
        var height = Children.Max(c => c.DesiredSize.Height);
        return new Windows.Foundation.Size(first + (second > 0 ? Spacing + second : 0), height);
    }

    protected override Windows.Foundation.Size ArrangeOverride(Windows.Foundation.Size final)
    {
        (first, second) = NameSplit.Of(final.Width, Children[0].DesiredSize.Width, Children.Count > 1 ? Children[1].DesiredSize.Width : 0, Spacing);
        Children[0].Arrange(new Windows.Foundation.Rect(0, 0, first, final.Height));
        if (Children.Count > 1) Children[1].Arrange(new Windows.Foundation.Rect(first + Spacing, 0, second, final.Height));
        return final;
    }
}
