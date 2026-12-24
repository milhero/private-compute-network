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
public partial class App : Application, IAppActions
{
    private static readonly TimeSpan StopTimeout = TimeSpan.FromSeconds(3);

    private readonly CancellationTokenSource lifetime = new();
    private readonly Lock renderGate = new();

    private DispatcherQueue dispatcher = null!;
    private Texts texts = null!;
    private SettingsService settings = null!;
    private LocalApiClient client = null!;
    private NetworkModel model = null!;
    private readonly Setup setup = new(Path.Combine(AppContext.BaseDirectory, "bin"), LocalApiConfig.DefaultDirectory());
    private PageData data = null!;
    private JobNotifier notifier = null!;
    private TrayIconController tray = null!;
    private MainWindow window = null!;
    private bool renderQueued;
    private bool quitting;

    public App()
    {
        InitializeComponent();
        // Leave a trace of anything that would end the app. A fault on the UI thread does not end
        // it: the app lives in the tray, and the next update draws the window anew.
        UnhandledException += (_, e) =>
        {
            CrashLog.Write("ui", e.Exception);
            e.Handled = true;
        };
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

        settings = new SettingsService(new SettingsStore(SettingsStore.DefaultPath()));
        texts = Localizer.Create(settings.Current);

        // %LOCALAPPDATA%\Private Compute Network\config\local-api.json, or PCN_CONFIG_DIR.
        client = new LocalApiClient(LocalApiConfig.DefaultFile());
        model = new NetworkModel(client, new NetworkModelOptions { Setup = () => setup.State });
        data = new PageData(client, TimeZoneInfo.Local);

        notifier = new JobNotifier(texts, state => settings.Current.Notifies(state));
        notifier.Invoked += (_, _) => dispatcher.TryEnqueue(CrashLog.Guard("notification", () => window.ShowWindow()));
        notifier.Register();

        window = new MainWindow(model, data, texts, settings, this);
        tray = new TrayIconController(texts, open: () => window.ShowWindow(), pause: SetPause, extend: ExtendThisPc, wake: Wake, setUp: SetUp, quit: Quit);

        model.Changed += (_, _) => QueueRender();
        model.JobFinished += (_, job) =>
        {
            notifier.Show(job);
            data.Invalidate();
            dispatcher.TryEnqueue(CrashLog.Guard("finished", () => window.DataChanged()));
        };
        AppInstance.GetCurrent().Activated += OnActivatedAgain;
        model.Start();

        var presence = new PresenceReporter(client, new Win32PresenceSource(),
            () => model.State.Connection == ConnectionState.Connected);
        _ = Task.Run(() => presence.RunAsync(lifetime.Token));

        Render();
        // Started from the Start menu or by clicking a notification: show the window. At sign-in,
        // stay in the tray.
        if (!startedAtSignIn || activation.Kind == ExtendedActivationKind.AppNotification)
            window.ShowWindow();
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
        tray.Update(model.State, texts, WakeFromTray());
        if (window.IsShown) window.Render();
    }

    /// <summary>Someone started the app again (or clicked a notification) while it runs: open the window.</summary>
    private void OnActivatedAgain(object? sender, AppActivationArguments args) =>
        dispatcher.TryEnqueue(CrashLog.Guard("activation", () => window.ShowWindow()));

    // MARK: Actions from the window and the tray

    public void SetPause(PauseMode mode)
    {
        if (mode.IsPaused()) settings.Update(s => s with { PauseChoice = mode });
        _ = Run(() => model.SetPauseAsync(mode, lifetime.Token));
    }

    public void PauseDevice(string device, PauseMode mode)
    {
        if (device == model.State.ThisDeviceName)
        {
            SetPause(mode);
            return;
        }
        _ = Run(async () =>
        {
            try
            {
                await client.SetPauseAsync(device, mode, lifetime.Token);
            }
            catch (BackendException e)
            {
                // The device keeps its state; say why the click did nothing.
                var key = mode.IsPaused() ? TextKeys.PauseDeviceFailed : TextKeys.ResumeDeviceFailed;
                var title = string.Format(texts.Culture, texts[key], device, texts.LoadProblem(e));
                dispatcher.TryEnqueue(CrashLog.Guard("pause", () => window.ShowProblem(title)));
            }
            await model.RefreshAsync(lifetime.Token);
        });
    }

    public void Extend(string device, DateTimeOffset? until) => _ = Run(async () =>
    {
        try
        {
            if (until is { } time) await client.ExtendAsync(device, time, lifetime.Token);
            else await client.EndExtensionAsync(device, lifetime.Token);
        }
        catch (BackendException e)
        {
            var title = string.Format(texts.Culture, texts[TextKeys.ExtendFailed], texts.LoadProblem(e));
            dispatcher.TryEnqueue(CrashLog.Guard("extend", () => window.ShowProblem(title)));
        }
        await model.RefreshAsync(lifetime.Token);
    });

    public void AskExtend(string device) => window.AskExtend(device);

    /// <summary>From the tray: a time, null to end the exception, or the question for another time.</summary>
    private void ExtendThisPc(DateTimeOffset? until, bool ask)
    {
        if (model.State.ThisDeviceName is not { } device) return;
        if (ask) AskExtend(device);
        else Extend(device, until);
    }

    public void Wake(string device) => _ = Run(() => model.WakeAsync(device, lifetime.Token));

    /// <summary>The device the tray menu offers to wake: the one chosen in the settings, while it sleeps.</summary>
    private string? WakeFromTray() =>
        settings.Current.WakeTarget is { } name && model.State.Devices.FirstOrDefault(d => d.Name == name) is { Online: false, Wakeable: true }
            ? name
            : null;

    public void Navigate(PageKind page) => window.Navigate(page);

    public void ShowLog(Job job) => window.ShowLog(job);

    public void ShowHistory(HistoryFilter filter) => window.ShowHistory(filter);

    public void ShowDevice(string device) => window.ShowDevice(device);

    /// <summary>Applies a change of language, look or font size to everything on screen.</summary>
    public void Restyle()
    {
        texts = Localizer.Create(settings.Current);
        notifier.Texts = texts;
        tray.SetTexts(texts);
        tray.Update(model.State, texts, WakeFromTray());
        window.Rebuild(texts);
    }

    public void SetUp()
    {
        // The window stays open afterwards: what comes next, pcn invite for example, is typed there.
        var terminal = new System.Diagnostics.ProcessStartInfo("cmd.exe", "/k pcn setup")
        {
            UseShellExecute = false,
            WorkingDirectory = Environment.GetFolderPath(Environment.SpecialFolder.UserProfile),
        };
        terminal.Environment["PATH"] = setup.Programs + Path.PathSeparator + Environment.GetEnvironmentVariable("PATH");
        System.Diagnostics.Process.Start(terminal)?.Dispose();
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
        catch (BackendException)
        {
            // Shown by the model's state where it matters.
        }
    }

    public async void Quit()
    {
        if (quitting) return;
        quitting = true;
        lifetime.Cancel();
        tray.Dispose();
        window.CloseForGood();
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
