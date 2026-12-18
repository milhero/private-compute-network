using System.Security;
using Microsoft.Win32;
using PCN.Core.Settings;

namespace PCN.Tray.Services;

/// <summary>
/// "Open at sign-in" for an unpackaged app: a value in the user's Run key that starts this
/// executable with <c>--background</c>. Task Manager's "Startup apps" can switch such an entry off
/// separately; that choice is honoured, and turning the option on here switches it back on.
/// </summary>
internal static class LoginItem
{
    private const string RunKey = @"Software\Microsoft\Windows\CurrentVersion\Run";
    private const string ApprovedKey = @"Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run";

    private static string ExecutablePath => Environment.ProcessPath ?? Path.Combine(AppContext.BaseDirectory, "PCN.Tray.exe");

    public static bool IsEnabled
    {
        get
        {
            try
            {
                using var run = Registry.CurrentUser.OpenSubKey(RunKey);
                if (!StartupCommand.Matches(run?.GetValue(StartupCommand.ValueName) as string, ExecutablePath)) return false;
                using var approved = Registry.CurrentUser.OpenSubKey(ApprovedKey);
                // Task Manager stores 12 bytes; an odd first byte means "disabled".
                return approved?.GetValue(StartupCommand.ValueName) is not byte[] { Length: > 0 } state || (state[0] & 1) == 0;
            }
            catch (Exception e) when (e is SecurityException or UnauthorizedAccessException or IOException)
            {
                return false;
            }
        }
    }

    /// <summary>Adds or removes the entry. Returns false when the registry refused.</summary>
    public static bool Set(bool enabled)
    {
        try
        {
            using var run = Registry.CurrentUser.CreateSubKey(RunKey);
            using var approved = Registry.CurrentUser.OpenSubKey(ApprovedKey, writable: true);
            if (enabled)
            {
                run.SetValue(StartupCommand.ValueName, StartupCommand.For(ExecutablePath), RegistryValueKind.String);
                approved?.DeleteValue(StartupCommand.ValueName, throwOnMissingValue: false);
            }
            else
            {
                run.DeleteValue(StartupCommand.ValueName, throwOnMissingValue: false);
                approved?.DeleteValue(StartupCommand.ValueName, throwOnMissingValue: false);
            }
            return true;
        }
        catch (Exception e) when (e is SecurityException or UnauthorizedAccessException or IOException)
        {
            return false;
        }
    }
}
