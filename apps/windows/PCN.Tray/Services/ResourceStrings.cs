using Microsoft.Windows.ApplicationModel.Resources;
using PCN.Core.Display;

namespace PCN.Tray.Services;

/// <summary>
/// The strings in Strings/&lt;language&gt;/Resources.resw, in the user's Windows display language
/// (English or German; anything else falls back to English).
/// </summary>
internal sealed class ResourceStrings : IStrings
{
    private readonly ResourceLoader? loader = Create();
    private readonly Dictionary<string, string> cache = [];

    /// <summary>Reads PCN.Tray.pri next to the executable; null if it is missing or unreadable.</summary>
    private static ResourceLoader? Create()
    {
        try
        {
            return new ResourceLoader();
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
                value = loader?.GetString(key) ?? "";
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
