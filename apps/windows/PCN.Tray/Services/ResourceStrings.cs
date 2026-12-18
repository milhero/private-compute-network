using Microsoft.Windows.ApplicationModel.Resources;
using PCN.Core.Display;

namespace PCN.Tray.Services;

/// <summary>
/// The strings in Strings/&lt;language&gt;/Resources.resw: in the language the user chose in the
/// app, else in the Windows display language (English or German; anything else falls back to
/// English).
/// </summary>
internal sealed class ResourceStrings : IStrings
{
    private readonly Func<string, string?>? lookup;
    private readonly Dictionary<string, string> cache = [];

    public ResourceStrings(string? language = null)
    {
        lookup = Create(language);
    }

    /// <summary>Reads PCN.Tray.pri next to the executable; null if it is missing or unreadable.</summary>
    private static Func<string, string?>? Create(string? language)
    {
        try
        {
            if (language is null)
            {
                var loader = new ResourceLoader();
                return loader.GetString;
            }
            var manager = new ResourceManager();
            var context = manager.CreateResourceContext();
            context.QualifierValues["Language"] = language;
            var map = manager.MainResourceMap.GetSubtree("Resources");
            return key => map.TryGetValue(key, context)?.ValueAsString;
        }
        catch (Exception e) when (e is System.Runtime.InteropServices.COMException or FileNotFoundException)
        {
            return null;
        }
    }

    public string Get(string key)
    {
        lock (cache)
        {
            if (cache.TryGetValue(key, out var cached)) return cached;
            string value;
            try
            {
                value = lookup?.Invoke(key) ?? "";
            }
            catch (Exception e) when (e is System.Runtime.InteropServices.COMException or ArgumentException)
            {
                value = "";
            }
            // A missing string shows its key rather than nothing.
            if (string.IsNullOrEmpty(value)) value = key;
            cache[key] = value;
            return value;
        }
    }
}
