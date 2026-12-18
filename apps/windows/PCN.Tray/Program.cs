using Microsoft.UI.Dispatching;
using Microsoft.UI.Xaml;
using Microsoft.Windows.AppLifecycle;
using PCN.Core.LocalApi;
using PCN.Core.Settings;
using PCN.Tray.Services;

namespace PCN.Tray;

/// <summary>
/// Entry point. Only one copy of the app runs: a second start (from the Start menu, at sign-in or
/// by clicking a notification) hands over to the running copy, which opens its window.
/// </summary>
public static class Program
{
    [STAThread]
    private static int Main(string[] args)
    {
        WinRT.ComWrappersSupport.InitializeComWrappers();

        var activation = AppInstance.GetCurrent().GetActivatedEventArgs();
        var main = AppInstance.FindOrRegisterForKey(LocalApiConfig.InstanceKey(Environment.GetEnvironmentVariable(LocalApiConfig.ConfigDirVariable)));
        if (!main.IsCurrent)
        {
            // Started at sign-in while already running: nothing to do.
            if (!StartedAtSignIn(args)) HandOver(main, activation);
            return 0;
        }

        Application.Start(_ignored =>
        {
            var context = new DispatcherQueueSynchronizationContext(DispatcherQueue.GetForCurrentThread());
            SynchronizationContext.SetSynchronizationContext(context);
            _ = new App();
        });
        return 0;
    }

    /// <summary>Whether Windows started the app at sign-in (the Run entry adds --background).</summary>
    internal static bool StartedAtSignIn(IEnumerable<string> args) =>
        args.Contains(StartupCommand.BackgroundArgument, StringComparer.OrdinalIgnoreCase);

    /// <summary>
    /// Passes this start to the running copy. The wait must not block the STA, so it pumps COM
    /// messages with CoWaitForMultipleObjects while another thread does the redirection.
    /// </summary>
    private static void HandOver(AppInstance main, AppActivationArguments activation)
    {
        // The running copy has no window in front; let it take the foreground for its window.
        NativeMethods.AllowSetForegroundWindow(main.ProcessId);

        using var done = new ManualResetEvent(false);
        _ = Task.Run(async () =>
        {
            try
            {
                await main.RedirectActivationToAsync(activation);
            }
            finally
            {
                done.Set();
            }
        });
        _ = NativeMethods.CoWaitForMultipleObjects(
            NativeMethods.CwmoDefault, NativeMethods.Infinite, 1, [done.SafeWaitHandle.DangerousGetHandle()], out _);
    }
}
