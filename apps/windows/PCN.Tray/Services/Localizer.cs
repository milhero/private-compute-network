using System.Globalization;
using PCN.Core.Display;
using PCN.Core.Settings;

namespace PCN.Tray.Services;

/// <summary>The words and formats the user chose: the app's language over Windows', and formats from either.</summary>
internal static class Localizer
{
    /// <summary>The resource language for a choice; null follows Windows.</summary>
    public static string? Language(AppLanguage language) => language switch
    {
        AppLanguage.De => "de-DE",
        AppLanguage.En => "en-US",
        _ => null,
    };

    public static Texts Create(AppSettings settings)
    {
        var language = Language(settings.Language);
        var culture = settings.Formats == FormatSource.System
            ? CultureInfo.CurrentCulture
            : language is not null ? CultureInfo.GetCultureInfo(language) : CultureInfo.CurrentUICulture;
        return new Texts(new ResourceStrings(language), culture);
    }
}
