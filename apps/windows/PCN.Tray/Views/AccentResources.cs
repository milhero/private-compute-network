using Microsoft.UI;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Media;

namespace PCN.Tray.Views;

/// <summary>
/// The Windows controls take the app's accent instead of the Windows one. A panel in a flyout is no
/// child of the window, so it needs them again.
/// </summary>
internal static class AccentResources
{
    public static void Put(ResourceDictionary r, Palette palette)
    {
        var accent = palette.Accent.Color;
        var hover = Palette.Mix(accent, palette.IsLight ? Colors.Black : Colors.White, 0.1);
        var pressed = Palette.Mix(accent, palette.IsLight ? Colors.Black : Colors.White, 0.2);
        r["SystemAccentColor"] = accent;
        foreach (var key in new[] { "SystemAccentColorLight1", "SystemAccentColorLight2", "SystemAccentColorLight3", "SystemAccentColorDark1", "SystemAccentColorDark2", "SystemAccentColorDark3" })
            r[key] = accent;
        r["AccentFillColorDefaultBrush"] = new SolidColorBrush(accent);
        r["AccentFillColorSecondaryBrush"] = new SolidColorBrush(hover);
        r["AccentFillColorTertiaryBrush"] = new SolidColorBrush(pressed);
        r["TextOnAccentFillColorPrimaryBrush"] = palette.OnAccent;
        r["AccentTextFillColorPrimaryBrush"] = new SolidColorBrush(accent);
        // The controls the app uses read these directly rather than the accent brushes above.
        foreach (var key in new[] { "ToggleSwitchFillOn", "SliderTrackValueFill", "SliderThumbBackground", "ProgressBarForeground",
                     "RadioButtonOuterEllipseCheckedFill", "CheckBoxCheckBackgroundFillChecked", "AccentButtonBackground" })
            r[key] = new SolidColorBrush(accent);
        foreach (var key in new[] { "ToggleSwitchFillOnPointerOver", "SliderTrackValueFillPointerOver", "SliderThumbBackgroundPointerOver",
                     "RadioButtonOuterEllipseCheckedFillPointerOver", "CheckBoxCheckBackgroundFillCheckedPointerOver", "AccentButtonBackgroundPointerOver" })
            r[key] = new SolidColorBrush(hover);
        foreach (var key in new[] { "ToggleSwitchFillOnPressed", "SliderTrackValueFillPressed", "SliderThumbBackgroundPressed",
                     "RadioButtonOuterEllipseCheckedFillPressed", "CheckBoxCheckBackgroundFillCheckedPressed", "AccentButtonBackgroundPressed" })
            r[key] = new SolidColorBrush(pressed);
        r["AccentButtonForeground"] = palette.OnAccent;
        r["AccentButtonForegroundPointerOver"] = palette.OnAccent;
        r["AccentButtonForegroundPressed"] = palette.OnAccent;
    }
}
