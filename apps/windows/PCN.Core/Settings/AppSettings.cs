using System.Text.Json;
using PCN.Core.Models;

namespace PCN.Core.Settings;

/// <summary>The app's own preferences. Whether it opens at sign-in lives in the registry, not here.</summary>
public sealed record AppSettings
{
    /// <summary>Show a notification when a job finishes or fails.</summary>
    public bool NotifyOnFinish { get; init; } = true;

    /// <summary>The choice under "Pause this PC", remembered for the next time.</summary>
    public PauseMode PauseChoice { get; init; } = PauseMode.AfterJob;

    /// <summary>Which device "Wake" targets when several can be woken; null means the first one.</summary>
    public string? WakeTarget { get; init; }
}

/// <summary>
/// Reads and writes <see cref="AppSettings"/> as a small JSON file, by default
/// <c>%LOCALAPPDATA%\Private Compute Network\tray\settings.json</c>. A missing or damaged file
/// gives the defaults; the app never fails over its preferences.
/// </summary>
public sealed class SettingsStore(string path)
{
    public string Path { get; } = path;

    public static string DefaultPath(Func<string, string?>? environment = null)
    {
        environment ??= Environment.GetEnvironmentVariable;
        var localAppData = environment("LOCALAPPDATA") is { Length: > 0 } fromEnvironment
            ? fromEnvironment
            : Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
        return System.IO.Path.Combine(localAppData, "Private Compute Network", "tray", "settings.json");
    }

    public AppSettings Load()
    {
        try
        {
            return Parse(File.ReadAllBytes(Path));
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            return new AppSettings();
        }
    }

    public static AppSettings Parse(ReadOnlyMemory<byte> utf8)
    {
        var defaults = new AppSettings();
        try
        {
            using var doc = JsonDocument.Parse(utf8);
            var root = doc.RootElement;
            if (root.ValueKind != JsonValueKind.Object) return defaults;
            return new AppSettings
            {
                NotifyOnFinish = root.TryGetProperty("notifyOnFinish", out var notify) && notify.ValueKind is JsonValueKind.True or JsonValueKind.False
                    ? notify.GetBoolean()
                    : defaults.NotifyOnFinish,
                PauseChoice = root.TryGetProperty("pauseChoice", out var pause) && pause.ValueKind == JsonValueKind.String
                    && PauseModes.Parse(pause.GetString()) is var mode && mode.IsPaused()
                    ? mode
                    : defaults.PauseChoice,
                WakeTarget = root.TryGetProperty("wakeTarget", out var wake) && wake.ValueKind == JsonValueKind.String
                    && wake.GetString() is { Length: > 0 } target
                    ? target
                    : null,
            };
        }
        catch (JsonException)
        {
            return defaults;
        }
    }

    /// <summary>Writes the settings through a temporary file, so a crash never leaves half a file behind.</summary>
    public void Save(AppSettings settings)
    {
        Directory.CreateDirectory(System.IO.Path.GetDirectoryName(Path)!);
        var temporary = Path + ".tmp";
        File.WriteAllBytes(temporary, Serialize(settings));
        File.Move(temporary, Path, overwrite: true);
    }

    public static byte[] Serialize(AppSettings settings)
    {
        using var stream = new MemoryStream();
        using (var writer = new Utf8JsonWriter(stream, new JsonWriterOptions { Indented = true }))
        {
            writer.WriteStartObject();
            writer.WriteBoolean("notifyOnFinish", settings.NotifyOnFinish);
            writer.WriteString("pauseChoice", settings.PauseChoice.ToWire());
            if (settings.WakeTarget is { Length: > 0 } target) writer.WriteString("wakeTarget", target);
            writer.WriteEndObject();
        }
        return stream.ToArray();
    }
}

/// <summary>
/// The command line stored in the <c>HKCU\...\Run</c> key so the app opens at sign-in. Being
/// unpackaged, the app has no StartupTask; the registry value is the plain way.
/// </summary>
public static class StartupCommand
{
    /// <summary>Started at sign-in, the app stays in the tray instead of opening its window.</summary>
    public const string BackgroundArgument = "--background";

    /// <summary>The value name under the Run key.</summary>
    public const string ValueName = "Private Compute Network";

    public static string For(string executablePath) => $"\"{executablePath}\" {BackgroundArgument}";

    /// <summary>True when the stored command starts this executable (the app may have moved since).</summary>
    public static bool Matches(string? stored, string executablePath)
    {
        if (string.IsNullOrWhiteSpace(stored)) return false;
        var text = stored.Trim();
        string program;
        if (text.StartsWith('"'))
        {
            var end = text.IndexOf('"', 1);
            if (end < 0) return false;
            program = text[1..end];
        }
        else
        {
            var space = text.IndexOf(' ');
            program = space < 0 ? text : text[..space];
        }
        return string.Equals(
            System.IO.Path.GetFullPath(program), System.IO.Path.GetFullPath(executablePath), StringComparison.OrdinalIgnoreCase);
    }
}
