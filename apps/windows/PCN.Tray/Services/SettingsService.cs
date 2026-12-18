using PCN.Core.Settings;

namespace PCN.Tray.Services;

/// <summary>The app's preferences, kept in memory and written to disk on every change.</summary>
internal sealed class SettingsService(SettingsStore store)
{
    private AppSettings current = store.Load();

    public AppSettings Current => current;

    public void Update(Func<AppSettings, AppSettings> change)
    {
        var next = change(current);
        if (next == current) return;
        current = next;
        try
        {
            store.Save(next);
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            // Keep working with the change in memory; it is written again with the next one.
        }
    }
}
