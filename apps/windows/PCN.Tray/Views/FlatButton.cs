using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Controls.Primitives;
using Microsoft.UI.Xaml.Markup;
using Microsoft.UI.Xaml.Media;

namespace PCN.Tray.Views;

/// <summary>
/// A button that is only a surface under its content: list rows, pages, buttons in the design's
/// shape. The surface follows the pointer at once. The Fluent template fades every change of the
/// background over 83 ms, so a pointer that crosses a list leaves a trail of half-lit rows, and the
/// fade from transparent runs through white.
/// </summary>
internal sealed partial class FlatButton : Button
{
    private static readonly ControlTemplate Surface = (ControlTemplate)XamlReader.Load("""
        <ControlTemplate xmlns="http://schemas.microsoft.com/winfx/2006/xaml/presentation" TargetType="Button">
            <ContentPresenter Background="{TemplateBinding Background}" Foreground="{TemplateBinding Foreground}"
                Content="{TemplateBinding Content}" ContentTemplate="{TemplateBinding ContentTemplate}"
                BorderBrush="{TemplateBinding BorderBrush}" BorderThickness="{TemplateBinding BorderThickness}"
                CornerRadius="{TemplateBinding CornerRadius}" Padding="{TemplateBinding Padding}"
                HorizontalContentAlignment="{TemplateBinding HorizontalContentAlignment}"
                VerticalContentAlignment="{TemplateBinding VerticalContentAlignment}"
                AutomationProperties.AccessibilityView="Raw" />
        </ControlTemplate>
        """);

    private readonly Brush normal, hover, pressed;
    private readonly double hoverOpacity;
    private Brush? selected;

    public FlatButton(Brush normal, Brush hover, Brush pressed, Brush foreground, double hoverOpacity = 1)
    {
        (this.normal, this.hover, this.pressed, this.hoverOpacity) = (normal, hover, pressed, hoverOpacity);
        Template = Surface;
        Foreground = foreground;
        BorderThickness = new Thickness(0);
        RegisterPropertyChangedCallback(ButtonBase.IsPointerOverProperty, (_, _) => Paint());
        RegisterPropertyChangedCallback(ButtonBase.IsPressedProperty, (_, _) => Paint());
        RegisterPropertyChangedCallback(IsEnabledProperty, (_, _) => Paint());
        // Taken off the page under the pointer, it is told of no exit; it must not come back lit.
        Unloaded += (_, _) => Background = selected ?? this.normal;
        Loaded += (_, _) => Paint();
        Paint();
    }

    /// <summary>The surface of a chosen page or option; it stays while the pointer is on it. Null when not chosen.</summary>
    public Brush? Selected
    {
        get => selected;
        set
        {
            selected = value;
            AutomationProperties.SetItemStatus(this, value is null ? "" : "selected");
            Paint();
        }
    }

    private void Paint()
    {
        Background = !IsEnabled ? normal : IsPressed ? pressed : selected ?? (IsPointerOver ? hover : normal);
        if (hoverOpacity < 1) Opacity = IsEnabled && IsPointerOver ? hoverOpacity : 1;
    }
}
