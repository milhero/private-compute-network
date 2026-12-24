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
    public static TextBlock Mono(string text = "", double size = 13, Brush? brush = null, FontWeight? weight = null)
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

    /// <summary>
    /// A part of a page without a card around it: its title, a count or a control at the end, a
    /// line, and the content below.
    /// </summary>
    public static StackPanel Section(string title, Palette palette, UIElement content, FrameworkElement? end = null)
    {
        var header = Columns(Star, Auto);
        header.MinHeight = 28 * Ui.Scale;
        header.Children.Add(Text(title, 13, FontWeights.SemiBold, palette.Text));
        if (end is not null) header.Children.Add(end.At(1));
        var line = Hairline(palette);
        line.Margin = new Thickness(0, 4, 0, 0);
        return Stack(0, Orientation.Vertical, header, line, content);
    }

    /// <summary>The small grey title above a group, e.g. "Devices".</summary>
    public static TextBlock Caption(string text, Palette palette) =>
        Text(text, 12, FontWeights.Medium, palette.SecondaryText);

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
        Padding = padding ?? new Thickness(16),
        Child = child,
    };

    /// <summary>A button in the design's shape. The accent one is the main action of its group.</summary>
    public static Button Button(string text, Palette palette, bool accent = false, string? glyph = null, bool quiet = false)
    {
        var content = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 7 };
        var foreground = accent ? palette.OnAccent : quiet ? palette.SecondaryText : palette.Text;
        if (glyph is not null) content.Children.Add(Glyph(glyph, 12, foreground));
        content.Children.Add(Text(text, 13, FontWeights.Medium, foreground));
        var button = accent ? new FlatButton(palette.Accent, palette.Accent, palette.Accent, foreground, hoverOpacity: 0.88)
            : quiet ? new FlatButton(palette.Clear, palette.Hover, palette.Selection, foreground)
            : new FlatButton(palette.Selection, palette.Hover, palette.Line, foreground);
        button.Content = content;
        button.Padding = new Thickness(13, 0, 13, 0);
        button.Height = 32 * Ui.Scale;
        button.CornerRadius = new CornerRadius(Tokens.Radius.Control);
        button.VerticalAlignment = VerticalAlignment.Center;
        AutomationProperties.SetName(button, text);
        // The colours are set by hand, so a button that cannot be used fades instead.
        button.RegisterPropertyChangedCallback(Control.IsEnabledProperty, (_, _) => content.Opacity = button.IsEnabled ? 1 : 0.4);
        return button;
    }

    /// <summary>A flat button whose content is a layout, e.g. a list row; it highlights under the pointer.</summary>
    public static FlatButton RowButton(UIElement content, string name, Palette palette, Thickness? padding = null)
    {
        var button = new FlatButton(palette.Clear, palette.Hover, palette.Selection, palette.Text)
        {
            Content = content,
            HorizontalAlignment = HorizontalAlignment.Stretch,
            HorizontalContentAlignment = HorizontalAlignment.Stretch,
            Padding = padding ?? new Thickness(10, 6, 10, 6),
            CornerRadius = new CornerRadius(Tokens.Radius.Control),
        };
        AutomationProperties.SetName(button, name);
        return button;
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

    /// <summary>The sign of a state before a text that may be shortened.</summary>
    public static Grid Marked(StateMark mark, TextBlock text, double spacing = 8)
    {
        var grid = Columns(Auto, Star);
        grid.ColumnSpacing = spacing;
        grid.Children.Add(mark);
        grid.Children.Add(text.At(1));
        return grid;
    }

    /// <summary>A small button that is only an icon; its words are the tooltip.</summary>
    public static FlatButton IconButton(string glyph, string name, Palette palette)
    {
        var button = RowButton(Glyph(glyph, 13, palette.SecondaryText), name, palette, new Thickness(9, 0, 9, 0));
        button.Height = 32 * Ui.Scale;
        button.CornerRadius = new CornerRadius(Tokens.Radius.Control);
        ToolTipService.SetToolTip(button, name);
        return button;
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
    private readonly List<FlatButton> buttons = [];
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
            var button = new FlatButton(palette.Clear, palette.Hover, palette.Selection, palette.SecondaryText)
            {
                Content = Parts.Text(options[i], 13),
                Padding = new Thickness(12, 3, 12, 4),
                CornerRadius = new CornerRadius(4),
            };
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
            button.Selected = on ? palette.Selection : null;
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

/// <summary>One number with its title above and a detail below.</summary>
internal sealed record Figure(string Title, string Value, string Detail);

/// <summary>Figures side by side; in two rows when the page is too narrow for their values.</summary>
internal sealed class FigureRow : Grid
{
    private readonly Palette palette;
    private List<FrameworkElement> parts = [];
    private int columns;

    public FigureRow(Palette palette)
    {
        this.palette = palette;
        ColumnSpacing = Ui.Gap;
        RowSpacing = Ui.Gap;
        SizeChanged += (_, e) => Arrange(e.NewSize.Width);
    }

    public void Show(IEnumerable<Figure> figures)
    {
        parts = figures.Select(f => (FrameworkElement)Parts.Stack(2, Orientation.Vertical,
            Parts.Text(f.Title, 13, brush: palette.SecondaryText),
            Parts.Text(f.Value, 20, FontWeights.SemiBold, palette.Text),
            Parts.Text(f.Detail, 12, brush: palette.SecondaryText))).ToList();
        columns = 0;
        Arrange(ActualWidth);
    }

    private void Clear()
    {
        Children.Clear();
        ColumnDefinitions.Clear();
        RowDefinitions.Clear();
    }

    private void Arrange(double width)
    {
        if (parts.Count == 0) return;
        var fit = width > 0 && (width - (parts.Count - 1) * Ui.Gap) / parts.Count < 150 * Ui.Scale ? (parts.Count + 1) / 2 : parts.Count;
        if (fit == columns) return;
        columns = fit;
        Clear();
        for (var c = 0; c < columns; c++) ColumnDefinitions.Add(new ColumnDefinition { Width = Parts.Star });
        for (var r = 0; r < (parts.Count + columns - 1) / columns; r++) RowDefinitions.Add(new RowDefinition { Height = Parts.Auto });
        for (var i = 0; i < parts.Count; i++) Children.Add(parts[i].At(i % columns, i / columns));
    }
}
