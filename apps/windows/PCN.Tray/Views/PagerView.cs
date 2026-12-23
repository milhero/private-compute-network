using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using PCN.Core.Display;

namespace PCN.Tray.Views;

/// <summary>Which rows of a long list show, and the numbers of its pages to turn to.</summary>
internal sealed class PagerView : Grid
{
    private readonly Palette palette;
    private readonly Texts texts;

    public PagerView(Palette palette, Texts texts)
    {
        this.palette = palette;
        this.texts = texts;
        // The numbers stand in the middle of the table, whatever the text beside them says.
        ColumnDefinitions.Add(new ColumnDefinition { Width = Parts.Star });
        ColumnDefinitions.Add(new ColumnDefinition { Width = Parts.Auto });
        ColumnDefinitions.Add(new ColumnDefinition { Width = Parts.Star });
        Margin = new Thickness(0, 12, 0, 2);
        Visibility = Visibility.Collapsed;
    }

    /// <summary>A page was asked for, numbered from 1.</summary>
    public event EventHandler<int>? Chosen;

    /// <param name="more">The hub has rows after the last known one.</param>
    /// <param name="narrow">There is room for the numbers only.</param>
    public void Show(int page, int size, int rows, bool more, bool narrow)
    {
        Children.Clear();
        var count = Pages.Count(rows, size);
        Visibility = count > 1 || more ? Visibility.Visible : Visibility.Collapsed;
        if (Visibility == Visibility.Collapsed) return;
        if (!narrow) Children.Add(Parts.Text(texts.PageRange(page, size, rows, more), 12, brush: palette.TertiaryText));
        var numbers = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 2 }.At(1);
        numbers.Children.Add(Arrow(Glyphs.Left, TextKeys.PagePrevious, page - 1, page > 1));
        foreach (var number in Pages.Numbers(page, count)) numbers.Children.Add(number is { } n ? Number(n, n == page) : Gap());
        if (more) numbers.Children.Add(Gap());
        numbers.Children.Add(Arrow(Glyphs.Right, TextKeys.PageNext, page + 1, page < count || more));
        Children.Add(numbers);
    }

    private FlatButton Button(UIElement content, string name, int page)
    {
        var button = Parts.RowButton(content, name, palette, new Thickness(0));
        button.MinWidth = button.Height = 30 * Ui.Scale;
        button.HorizontalContentAlignment = HorizontalAlignment.Center;
        button.Click += (_, _) => Chosen?.Invoke(this, page);
        return button;
    }

    private FlatButton Number(int page, bool open)
    {
        var text = page.ToString("N0", texts.Culture);
        var button = Button(Parts.Text(text, 12.5, brush: open ? palette.Text : palette.SecondaryText), string.Format(texts.Culture, texts[TextKeys.PageNumber], text), page);
        if (open) button.Selected = palette.Selection;
        return button;
    }

    private FlatButton Arrow(string glyph, string key, int page, bool possible)
    {
        var button = Button(Parts.Glyph(glyph, 10, palette.SecondaryText), texts[key], page);
        ToolTipService.SetToolTip(button, texts[key]);
        button.IsEnabled = possible;
        button.Opacity = possible ? 1 : 0.35;
        return button;
    }

    private TextBlock Gap()
    {
        var gap = Parts.Text("…", 12.5, brush: palette.TertiaryText);
        gap.Width = 30 * Ui.Scale;
        gap.TextAlignment = TextAlignment.Center;
        return gap;
    }
}
