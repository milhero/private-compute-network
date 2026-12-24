using System.Text.Json;
using PCN.Core.Models;

namespace PCN.Core.Settings;

/// <summary>The language of the app's words; <see cref="System"/> follows Windows.</summary>
public enum AppLanguage
{
    System,
    De,
    En,
}

/// <summary>Where dates, times and numbers take their format from: the app's language or the Windows region.</summary>
public enum FormatSource
{
    Language,
    System,
}

public enum AppTheme
{
    System,
    Light,
    Dark,
}

public enum FontSize
{
    Small,
    Normal,
    Large,
}

/// <summary>Where the window was when it was last closed, in screen pixels.</summary>
public sealed record WindowBounds(int X, int Y, int Width, int Height, bool Maximized);

/// <summary>The work area of one screen, in screen pixels.</summary>
public readonly record struct ScreenArea(int X, int Y, int Width, int Height);

/// <summary>The app's own preferences. Whether it opens at sign-in lives in the registry, not here.</summary>
public sealed record AppSettings
{
    /// <summary>The file format this version writes; files without a version come from the tray-only app.</summary>
    public const int CurrentVersion = 2;

    public AppLanguage Language { get; init; } = AppLanguage.System;
    public FormatSource Formats { get; init; } = FormatSource.Language;
    public AppTheme Theme { get; init; } = AppTheme.System;

    public FontSize FontSize { get; init; } = FontSize.Normal;

    /// <summary>Closing the window keeps the app in the tray; off, closing quits.</summary>
    public bool CloseToTray { get; init; } = true;

    /// <summary>Show a notification when a job fails.</summary>
    public bool NotifyOnFail { get; init; } = true;

    /// <summary>Show a notification when a job succeeds.</summary>
    public bool NotifyOnFinish { get; init; }

    /// <summary>The choice under "Pause this PC", remembered for the next time.</summary>
    public PauseMode PauseChoice { get; init; } = PauseMode.AfterJob;

    /// <summary>Which device "Wake" targets when several can be woken; null means the first one.</summary>
    public string? WakeTarget { get; init; }

    /// <summary>Null until the window was closed once.</summary>
    public WindowBounds? Window { get; init; }

    /// <summary>The failed jobs the user marked as settled, the latest last; they no longer show as open.</summary>
    public IReadOnlyList<string> Settled { get; init; } = [];

    /// <summary>A failed job counts as open for a day, so older marks are not needed again.</summary>
    private const int MostSettled = 100;

    public AppSettings Settle(IEnumerable<string> jobs) =>
        this with { Settled = Settled.Concat(jobs).Distinct().TakeLast(MostSettled).ToList() };

    /// <summary>Whether the user wants to hear about a job that ended this way.</summary>
    public bool Notifies(JobState state) => state.IsFailure() ? NotifyOnFail : state == JobState.Succeeded && NotifyOnFinish;
}

/// <summary>Puts a saved window back where it was, as long as that place is still on a screen.</summary>
public static class WindowPlacement
{
    /// <summary>How much of the title bar must be on a screen for the window to be reachable.</summary>
    private const int TitleHeight = 40;
    private const int MinimumVisibleWidth = 120;

    /// <summary>
    /// The saved bounds, shrunk to fit and moved fully onto the screen that shows most of the
    /// title bar; null when no screen shows enough of it (a screen was unplugged), so the window
    /// opens at its default place.
    /// </summary>
    public static WindowBounds? Fit(WindowBounds? saved, IReadOnlyList<ScreenArea> screens)
    {
        if (saved is null || saved.Width <= 0 || saved.Height <= 0) return null;
        ScreenArea? best = null;
        var bestWidth = 0;
        foreach (var screen in screens)
        {
            var width = Overlap(saved.X, saved.Width, screen.X, screen.Width);
            var height = Overlap(saved.Y, TitleHeight, screen.Y, screen.Height);
            if (height < TitleHeight / 2 || width < MinimumVisibleWidth || width <= bestWidth) continue;
            best = screen;
            bestWidth = width;
        }
        if (best is not { } area) return null;
        var w = Math.Min(saved.Width, area.Width);
        var h = Math.Min(saved.Height, area.Height);
        var x = Math.Clamp(saved.X, area.X, area.X + area.Width - w);
        var y = Math.Clamp(saved.Y, area.Y, area.Y + area.Height - h);
        return saved with { X = x, Y = y, Width = w, Height = h };
    }

    private static int Overlap(int start, int length, int areaStart, int areaLength) =>
        Math.Max(0, Math.Min(start + length, areaStart + areaLength) - Math.Max(start, areaStart));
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
            var versioned = root.TryGetProperty("version", out var v) && v.ValueKind == JsonValueKind.Number;
            var finish = Bool(root, "notifyOnFinish");
            // The tray-only app had one switch for every finished job; it keeps meaning both.
            var fail = versioned ? Bool(root, "notifyOnFail") : finish;
            return new AppSettings
            {
                Language = Enum(root, "language", defaults.Language),
                Formats = Enum(root, "formats", defaults.Formats),
                Theme = Enum(root, "theme", defaults.Theme),
                FontSize = Enum(root, "fontSize", defaults.FontSize),
                CloseToTray = Bool(root, "closeToTray") ?? defaults.CloseToTray,
                NotifyOnFinish = finish ?? defaults.NotifyOnFinish,
                NotifyOnFail = fail ?? defaults.NotifyOnFail,
                PauseChoice = root.TryGetProperty("pauseChoice", out var pause) && pause.ValueKind == JsonValueKind.String
                    && PauseModes.Parse(pause.GetString()) is var mode && mode.IsPaused()
                    ? mode
                    : defaults.PauseChoice,
                WakeTarget = root.TryGetProperty("wakeTarget", out var wake) && wake.ValueKind == JsonValueKind.String
                    && wake.GetString() is { Length: > 0 } target
                    ? target
                    : null,
                Window = ReadWindow(root),
                Settled = root.TryGetProperty("settled", out var settled) && settled.ValueKind == JsonValueKind.Array
                    ? settled.EnumerateArray().Where(j => j.ValueKind == JsonValueKind.String).Select(j => j.GetString()!).ToList()
                    : defaults.Settled,
            };
        }
        catch (JsonException)
        {
            return defaults;
        }
    }

    private static bool? Bool(JsonElement root, string name) =>
        root.TryGetProperty(name, out var value) && value.ValueKind is JsonValueKind.True or JsonValueKind.False ? value.GetBoolean() : null;

    private static T Enum<T>(JsonElement root, string name, T fallback) where T : struct, Enum =>
        root.TryGetProperty(name, out var value) && value.ValueKind == JsonValueKind.String
        && System.Enum.TryParse<T>(value.GetString(), ignoreCase: true, out var parsed) && System.Enum.IsDefined(parsed)
        && !int.TryParse(value.GetString(), out _)
            ? parsed
            : fallback;

    private static WindowBounds? ReadWindow(JsonElement root)
    {
        if (!root.TryGetProperty("window", out var w) || w.ValueKind != JsonValueKind.Object) return null;
        int? Int(string name) => w.TryGetProperty(name, out var p) && p.ValueKind == JsonValueKind.Number && p.TryGetInt32(out var i) ? i : null;
        if (Int("x") is not { } x || Int("y") is not { } y || Int("width") is not { } width || Int("height") is not { } height) return null;
        return new WindowBounds(x, y, width, height, Bool(w, "maximized") ?? false);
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
        static string Lower<T>(T value) where T : struct, Enum => value.ToString().ToLowerInvariant();
        using var stream = new MemoryStream();
        using (var writer = new Utf8JsonWriter(stream, new JsonWriterOptions { Indented = true }))
        {
            writer.WriteStartObject();
            writer.WriteNumber("version", AppSettings.CurrentVersion);
            writer.WriteString("language", Lower(settings.Language));
            writer.WriteString("formats", Lower(settings.Formats));
            writer.WriteString("theme", Lower(settings.Theme));
            writer.WriteString("fontSize", Lower(settings.FontSize));
            writer.WriteBoolean("closeToTray", settings.CloseToTray);
            writer.WriteBoolean("notifyOnFail", settings.NotifyOnFail);
            writer.WriteBoolean("notifyOnFinish", settings.NotifyOnFinish);
            writer.WriteString("pauseChoice", settings.PauseChoice.ToWire());
            if (settings.WakeTarget is { Length: > 0 } target) writer.WriteString("wakeTarget", target);
            if (settings.Window is { } w)
            {
                writer.WriteStartObject("window");
                writer.WriteNumber("x", w.X);
                writer.WriteNumber("y", w.Y);
                writer.WriteNumber("width", w.Width);
                writer.WriteNumber("height", w.Height);
                writer.WriteBoolean("maximized", w.Maximized);
                writer.WriteEndObject();
            }
            if (settings.Settled.Count > 0)
            {
                writer.WriteStartArray("settled");
                foreach (var job in settings.Settled) writer.WriteStringValue(job);
                writer.WriteEndArray();
            }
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
