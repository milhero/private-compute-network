using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using PCN.Core.Display;

namespace PCN.Tray.Views;

/// <summary>The title bar: the small logo in the accent and the app's name. Windows draws the caption buttons.</summary>
internal sealed class AppTitleBar : Grid
{
    public AppTitleBar(Palette palette, Texts texts)
    {
        Height = Ui.TitleHeight;
        Background = palette.Sidebar;
        BorderBrush = palette.Line;
        BorderThickness = new Thickness(0, 0, 0, 1);
        var row = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 9, Margin = new Thickness(14, 0, 0, 0), VerticalAlignment = VerticalAlignment.Center };
        row.Children.Add(LogoMark.Create(palette, 18));
        row.Children.Add(Parts.Text(texts[TextKeys.AppName], 12.5, brush: palette.SecondaryText));
        Children.Add(row);
    }
}
