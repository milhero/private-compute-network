namespace PCN.Core.Display;

/// <summary>
/// Looks up a localized format string by key. The tray app reads its .resw resources (English and
/// German); the tests read the same files directly.
/// </summary>
public interface IStrings
{
    /// <summary>The string for the key in the user's language, or the key itself when it is missing.</summary>
    string Get(string key);
}
