using Microsoft.UI.Dispatching;
using Microsoft.UI.Xaml;
using Microsoft.Windows.AppLifecycle;
using PCN.Core.Display;
using PCN.Core.LocalApi;
using PCN.Core.Models;
using PCN.Core.Presence;
using PCN.Core.Settings;
using PCN.Core.State;
using PCN.Tray.Services;
using PCN.Tray.Views;

namespace PCN.Tray;

/// <summary>
/// Wires everything together: the model that talks to the local agent, the tray icon, the window,
/// notifications and the presence reports. Lives until Quit.
/// </summary>
public partial class App : Application, IFlyoutActions
{
    private static readonly TimeSpan StopTimeout = TimeSpan.FromSeconds(3);

    private readonly CancellationTokenSource lifetime = new();
    private readonly Lock renderGate = new();

    private DispatcherQueue dispatcher = null!;
    private Texts texts = null!;
    private SettingsService settings = null!;
    private LocalApiClient client = null!;
    private NetworkModel model = null!;
    private JobNotifier notifier = null!;
    private TrayIconController tray = null!;
    private FlyoutWindow flyout = null!;
    private bool renderQueued;
    private bool quitting;

    public App()
    {
        InitializeComponent();
        // Leave a trace of anything that would end the app.
        UnhandledException += (_, e) => CrashLog.Write("ui", e.Exception);
        AppDomain.CurrentDomain.UnhandledException += (_, e) => CrashLog.Write("app", e.ExceptionObject as Exception);
        TaskScheduler.UnobservedTaskException += (_, e) => CrashLog.Write("task", e.Exception);
    }

    protected override void OnLaunched(LaunchActivatedEventArgs args)
    {
        // The app lives in the tray: hiding or closing the window must not end it, only Quit does.
        DispatcherShutdownMode = DispatcherShutdownMode.OnExplicitShutdown;
        dispatcher = DispatcherQueue.GetForCurrentThread();
        var activation = AppInstance.GetCurrent().GetActivatedEventArgs();
        var startedAtSignIn = Program.StartedAtSignIn(Environment.GetCommandLineArgs());

        texts = new Texts(new ResourceStrings());
        settings = new SettingsService(new SettingsStore(SettingsStore.DefaultPath()));

        // %LOCALAPPDATA%\Private Compute Network\config\local-api.json, or PCN_CONFIG_DIR.
        client = new LocalApiClient(LocalApiConfig.DefaultFile());
        model = new NetworkModel(client);

        notifier = new JobNotifier(texts, state => settings.Current.Notifies(state));
        notifier.Invoked += (_, _) => dispatcher.TryEnqueue(CrashLog.Guard("notification", () => flyout.ShowFlyout(nearCursor: false)));
        notifier.Register();

        flyout = new FlyoutWindow(model, texts, settings, notifier, this);
        tray = new TrayIconController(texts,
            toggle: () => flyout.Toggle(),
            open: () => flyout.ShowFlyout(nearCursor: false),
            quit: Quit);

        model.Changed += (_, _) => QueueRender();
        model.JobFinished += (_, job) => notifier.Show(job);
        AppInstance.GetCurrent().Activated += OnActivatedAgain;
        model.Start();

        var presence = new PresenceReporter(client, new Win32PresenceSource(),
            () => model.State.Connection == ConnectionState.Connected);
        _ = Task.Run(() => presence.RunAsync(lifetime.Token));

        Render();
        // Started from the Start menu or by clicking a notification: show the window, so the user
        // sees the app is there even when Windows tucks the icon away. At sign-in, stay in the tray.
        if (!startedAtSignIn || activation.Kind == ExtendedActivationKind.AppNotification)
            flyout.ShowFlyout(nearCursor: false);
    }

    /// <summary>Model changes arrive on background threads; they are drawn once per UI turn.</summary>
    private void QueueRender()
    {
        lock (renderGate)
        {
            if (renderQueued) return;
            renderQueued = true;
        }
        dispatcher.TryEnqueue(CrashLog.Guard("render", () =>
        {
            lock (renderGate) renderQueued = false;
            Render();
        }));
    }

    private void Render()
    {
        if (quitting) return;
        tray.Update(model.State, texts);
        flyout.Render();
    }

    /// <summary>Someone started the app again (or clicked a notification) while it runs: open the window.</summary>
    private void OnActivatedAgain(object? sender, AppActivationArguments args) =>
        dispatcher.TryEnqueue(CrashLog.Guard("activation", () => flyout.ShowFlyout(nearCursor: false)));

    // MARK: Actions from the window

    public void SetPause(PauseMode mode) => _ = Run(() => model.SetPauseAsync(mode, lifetime.Token));

    public void Wake(string device) => _ = Run(() => model.WakeAsync(device, lifetime.Token));

    public void SetNotifications(bool enabled)
    {
        settings.Update(s => s with { NotifyOnFinish = enabled });
        Render();
    }

    public void SetOpenAtSignIn(bool enabled)
    {
        LoginItem.Set(enabled);
        Render();
    }

    private static async Task Run(Func<Task> action)
    {
        try
        {
            await action();
        }
        catch (OperationCanceledException)
        {
            // The app is quitting.
        }
    }

    public async void Quit()
    {
        if (quitting) return;
        quitting = true;
        lifetime.Cancel();
        tray.Dispose();
        flyout.CloseForGood();
        notifier.Unregister();
        try
        {
            await model.StopAsync().WaitAsync(StopTimeout);
        }
        catch (TimeoutException)
        {
            // Quit anyway; the open requests end with the process.
        }
        finally
        {
            client.Dispose();
            Exit();
        }
    }
}
