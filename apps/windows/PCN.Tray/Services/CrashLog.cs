using Microsoft.UI.Dispatching;
using PCN.Core.Settings;

namespace PCN.Tray.Services;

/// <summary>
/// Writes errors that would end the app to <c>%LOCALAPPDATA%\Private Compute Network\tray\crash.log</c>,
/// next to the settings, so a crash leaves more behind than a Windows error report. The file stays small.
/// </summary>
internal static class CrashLog
{
    private const long MaxBytes = 256 * 1024;
    private static readonly Lock Gate = new();

    public static string FilePath { get; } =
        Path.Combine(Path.GetDirectoryName(SettingsStore.DefaultPath())!, "crash.log");

    /// <summary>
    /// Runs work queued on the UI thread. An exception there would end the app without passing
    /// Application.UnhandledException; it is written down instead and the app carries on.
    /// </summary>
    public static DispatcherQueueHandler Guard(string source, Action action) => () =>
    {
        try
        {
            action();
        }
        catch (Exception e)
        {
            Write(source, e);
        }
    };

    public static void Write(string source, Exception? error)
    {
        try
        {
            lock (Gate)
            {
                Directory.CreateDirectory(Path.GetDirectoryName(FilePath)!);
                var file = new FileInfo(FilePath);
                if (file.Exists && file.Length > MaxBytes) File.Move(FilePath, FilePath + ".old", overwrite: true);
                File.AppendAllText(FilePath, $"{DateTimeOffset.Now:O} {source}: {error}{Environment.NewLine}");
            }
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            // Nothing else can be done about it here.
        }
    }
}
