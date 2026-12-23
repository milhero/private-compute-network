using Microsoft.UI;
using Microsoft.UI.Dispatching;
using Microsoft.UI.Windowing;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Input;
using Microsoft.UI.Xaml.Media;
using PCN.Core.Design;
using PCN.Core.Display;
using PCN.Core.Models;
using PCN.Core.Settings;
using PCN.Core.State;
using PCN.Tray.Services;
using PCN.Tray.Views;
using Windows.Graphics;

namespace PCN.Tray;

/// <summary>
/// The app's window: title bar, sidebar and one page at a time, built in code. Closing it keeps
/// the app in the tray or quits, as the settings say; size and place are remembered.
/// </summary>
internal sealed class MainWindow : Window
{
    private const int DefaultWidth = 1200;
    private const int DefaultHeight = 760;
    private const int MinimumWidth = 960;
    private const int MinimumHeight = 640;

    private readonly NetworkModel model;
    private readonly PageData data;
    private readonly SettingsService settings;
    private readonly IAppActions actions;
    private readonly Grid root = new();
    private readonly DispatcherQueueTimer ticker;
    private readonly DispatcherQueueTimer refreshSoon;
    private readonly OverlappedPresenter presenter;
    private readonly nint handle;
    private readonly Dictionary<PageKind, Screen> screens = [];
    private Texts texts;
    private SidebarView sidebar = null!;
    private Grid pageHost = null!;
    private PageKind page = PageKind.Overview;
    /// <summary>The device whose page is open or was open last.</summary>
    private string? device;
    private ViewContext context = null!;
    private bool builtLight;
    private RectInt32? restored;
    private bool placed;
    private bool quitting;
    private int seconds;

    public MainWindow(NetworkModel model, PageData data, Texts texts, SettingsService settings, IAppActions actions)
    {
        this.model = model;
        this.data = data;
        this.texts = texts;
        this.settings = settings;
        this.actions = actions;
        handle = WinRT.Interop.WindowNative.GetWindowHandle(this);

        Title = texts[TextKeys.AppName];
        ExtendsContentIntoTitleBar = true;
        AppWindow.TitleBar.PreferredHeightOption = TitleBarHeightOption.Tall;
        var icon = Path.Combine(AppContext.BaseDirectory, "Assets", "AppIcon.ico");
        if (File.Exists(icon)) AppWindow.SetIcon(icon);

        presenter = OverlappedPresenter.Create();
        presenter.IsResizable = true;
        presenter.IsMaximizable = true;
        presenter.IsMinimizable = true;
        AppWindow.SetPresenter(presenter);
        SetMinimumSize();

        Content = root;
        // F5 asks the hub again, like in a browser.
        var refresh = new KeyboardAccelerator { Key = Windows.System.VirtualKey.F5 };
        refresh.Invoked += (_, e) =>
        {
            e.Handled = true;
            data.Invalidate();
            screens[page].Reload();
            LoadSidebar();
        };
        root.KeyboardAccelerators.Add(refresh);
        root.KeyboardAcceleratorPlacementMode = KeyboardAcceleratorPlacementMode.Hidden;
        // Following Windows: a change of the Windows mode redraws the window in the other palette.
        root.ActualThemeChanged += (_, _) =>
        {
            if (IsLight() != builtLight) Build();
        };
        AppWindow.Closing += OnClosing;
        AppWindow.Changed += (_, e) =>
        {
            // Remember the last size and place that was not maximized, for the next start.
            if ((e.DidPositionChange || e.DidSizeChange) && presenter.State == OverlappedPresenterState.Restored)
                restored = new RectInt32(AppWindow.Position.X, AppWindow.Position.Y, AppWindow.Size.Width, AppWindow.Size.Height);
            KeepUpWithMinimizing();
        };

        ticker = DispatcherQueue.CreateTimer();
        ticker.Interval = TimeSpan.FromSeconds(1);
        ticker.Tick += (_, _) => CrashLog.Guard("tick", Tick)();

        // Several jobs often finish within moments; the open page loads again once for all of them.
        refreshSoon = DispatcherQueue.CreateTimer();
        refreshSoon.Interval = TimeSpan.FromSeconds(2);
        refreshSoon.IsRepeating = false;
        refreshSoon.Tick += (_, _) => CrashLog.Guard("refresh", () =>
        {
            if (IsShown && presenter.State != OverlappedPresenterState.Minimized) screens[page].Refresh();
        })();

        Build();
    }

    public bool IsShown { get; private set; }

    /// <summary>Minimized, nothing on the pages needs to move or load; back on screen, they catch up.</summary>
    private void KeepUpWithMinimizing()
    {
        if (!IsShown || quitting) return;
        if (presenter.State == OverlappedPresenterState.Minimized)
        {
            ticker.Stop();
        }
        else if (!ticker.IsRunning)
        {
            ticker.Start();
            Render();
            screens[page].Reload();
        }
    }

    private double Scale => NativeMethods.GetDpiForWindow(handle) is var dpi and > 0 ? dpi / 96.0 : 1.0;

    private void SetMinimumSize()
    {
        presenter.PreferredMinimumWidth = (int)(MinimumWidth * Scale);
        presenter.PreferredMinimumHeight = (int)(MinimumHeight * Scale);
    }

    // MARK: Building

    /// <summary>Builds everything again with new words, a new mode, accent or font size.</summary>
    public void Rebuild(Texts newTexts)
    {
        texts = newTexts;
        Title = texts[TextKeys.AppName];
        Build();
    }

    private void Build()
    {
        foreach (var screen in screens.Values) screen.Leave();
        screens.Clear();
        var current = settings.Current;
        root.RequestedTheme = current.Theme switch
        {
            AppTheme.Light => ElementTheme.Light,
            AppTheme.Dark => ElementTheme.Dark,
            _ => ElementTheme.Default,
        };
        Ui.Scale = current.FontSize switch
        {
            Core.Settings.FontSize.Small => Tokens.FontScale.Small,
            Core.Settings.FontSize.Large => Tokens.FontScale.Large,
            _ => Tokens.FontScale.Normal,
        };
        builtLight = IsLight();
        var palette = Palette.For(builtLight ? ElementTheme.Light : ElementTheme.Dark, current.Accent);
        ApplyAccent(palette);
        PaintCaptionButtons(palette);

        // Date pickers and other built-in controls speak the chosen language and formats too.
        if (texts.Culture.Name.Length > 0) root.Language = texts.Culture.Name;
        var ctx = context = new ViewContext(palette, texts, model, data, settings, actions, DispatcherQueue);
        root.Children.Clear();
        root.RowDefinitions.Clear();
        root.Background = palette.Background;
        root.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
        root.RowDefinitions.Add(new RowDefinition { Height = new GridLength(1, GridUnitType.Star) });
        var titleBar = new AppTitleBar(palette, texts);
        root.Children.Add(titleBar);
        SetTitleBar(titleBar);

        var body = Parts.Columns(Parts.Auto, Parts.Star).At(0, 1);
        sidebar = new SidebarView(ctx);
        body.Children.Add(sidebar);
        pageHost = new Grid().At(1);
        body.Children.Add(pageHost);
        root.Children.Add(body);

        screens[PageKind.Overview] = new OverviewScreen(ctx);
        screens[PageKind.Jobs] = new JobsScreen(ctx);
        screens[PageKind.History] = new HistoryScreen(ctx);
        screens[PageKind.Projects] = new ProjectsScreen(ctx);
        screens[PageKind.Statistics] = new StatisticsScreen(ctx);
        screens[PageKind.Settings] = new SettingsScreen(ctx);
        if (device is not null) screens[PageKind.Device] = new DeviceScreen(ctx, device);
        Navigate(page);
        if (IsShown) LoadSidebar();
    }

    private bool IsLight() => settings.Current.Theme switch
    {
        AppTheme.Light => true,
        AppTheme.Dark => false,
        _ => root.IsLoaded ? root.ActualTheme == ElementTheme.Light : Application.Current.RequestedTheme == ApplicationTheme.Light,
    };

    /// <summary>The Fluent controls (switches, sliders, progress) take the chosen accent instead of the Windows one.</summary>
    private void ApplyAccent(Palette palette)
    {
        var r = root.Resources;
        var accent = palette.AccentColor;
        var hover = Palette.Mix(accent, palette.IsLight ? Colors.Black : Colors.White, 0.1);
        var pressed = Palette.Mix(accent, palette.IsLight ? Colors.Black : Colors.White, 0.2);
        r["SystemAccentColor"] = accent;
        foreach (var key in new[] { "SystemAccentColorLight1", "SystemAccentColorLight2", "SystemAccentColorLight3", "SystemAccentColorDark1", "SystemAccentColorDark2", "SystemAccentColorDark3" })
            r[key] = accent;
        r["AccentFillColorDefaultBrush"] = new SolidColorBrush(accent);
        r["AccentFillColorSecondaryBrush"] = new SolidColorBrush(hover);
        r["AccentFillColorTertiaryBrush"] = new SolidColorBrush(pressed);
        r["TextOnAccentFillColorPrimaryBrush"] = palette.OnAccent;
        r["AccentTextFillColorPrimaryBrush"] = new SolidColorBrush(accent);
        // The controls the app uses read these directly rather than the accent brushes above.
        foreach (var key in new[] { "ToggleSwitchFillOn", "SliderTrackValueFill", "SliderThumbBackground", "ProgressBarForeground",
                     "RadioButtonOuterEllipseCheckedFill", "CheckBoxCheckBackgroundFillChecked", "AccentButtonBackground" })
            r[key] = new SolidColorBrush(accent);
        foreach (var key in new[] { "ToggleSwitchFillOnPointerOver", "SliderTrackValueFillPointerOver", "SliderThumbBackgroundPointerOver",
                     "RadioButtonOuterEllipseCheckedFillPointerOver", "CheckBoxCheckBackgroundFillCheckedPointerOver", "AccentButtonBackgroundPointerOver" })
            r[key] = new SolidColorBrush(hover);
        foreach (var key in new[] { "ToggleSwitchFillOnPressed", "SliderTrackValueFillPressed", "SliderThumbBackgroundPressed",
                     "RadioButtonOuterEllipseCheckedFillPressed", "CheckBoxCheckBackgroundFillCheckedPressed", "AccentButtonBackgroundPressed" })
            r[key] = new SolidColorBrush(pressed);
        r["AccentButtonForeground"] = palette.OnAccent;
        r["AccentButtonForegroundPointerOver"] = palette.OnAccent;
        r["AccentButtonForegroundPressed"] = palette.OnAccent;
    }

    private void PaintCaptionButtons(Palette palette)
    {
        var bar = AppWindow.TitleBar;
        bar.ButtonBackgroundColor = Colors.Transparent;
        bar.ButtonInactiveBackgroundColor = Colors.Transparent;
        bar.ButtonForegroundColor = palette.SecondaryText.Color;
        bar.ButtonInactiveForegroundColor = palette.TertiaryText.Color;
        bar.ButtonHoverBackgroundColor = palette.Hover.Color;
        bar.ButtonHoverForegroundColor = palette.Text.Color;
        bar.ButtonPressedBackgroundColor = palette.Selection.Color;
        bar.ButtonPressedForegroundColor = palette.Text.Color;
    }

    // MARK: Pages

    public void Navigate(PageKind kind)
    {
        if (screens.TryGetValue(page, out var old) && kind != page) old.Leave();
        page = kind;
        sidebar.Select(kind, kind == PageKind.Device ? device : null);
        pageHost.Children.Clear();
        var screen = screens[kind];
        pageHost.Children.Add(screen);
        screen.Render(model.State, DateTimeOffset.Now);
        if (IsShown) screen.Reload();
    }

    /// <summary>A running or waiting job's log opens beside the jobs, a finished one's beside the history.</summary>
    public void ShowLog(Job job)
    {
        if (job.State.IsActive() || job.State == JobState.Queued)
        {
            Navigate(PageKind.Jobs);
            ((JobsScreen)screens[PageKind.Jobs]).ShowLog(job);
            return;
        }
        Navigate(PageKind.History);
        ((HistoryScreen)screens[PageKind.History]).ShowLog(job);
    }

    public void ShowHistory(HistoryFilter filter)
    {
        ((HistoryScreen)screens[PageKind.History]).Choose(filter);
        Navigate(PageKind.History);
    }

    public void ShowDevice(string name)
    {
        if (name != device || !screens.ContainsKey(PageKind.Device)) screens[PageKind.Device] = new DeviceScreen(context, name);
        device = name;
        Navigate(PageKind.Device);
    }

    /// <summary>Shows the model's current state. Called on the UI thread.</summary>
    public void Render()
    {
        var state = model.State;
        var now = DateTimeOffset.Now;
        sidebar.Render(state, now);
        screens[page].Render(state, now);
    }

    /// <summary>A job finished or a device changed: what the pages loaded is out of date.</summary>
    public void DataChanged()
    {
        if (IsShown && !refreshSoon.IsRunning) refreshSoon.Start();
    }

    /// <summary>Tells about something that went wrong, in a dialog over the window; only while it shows.</summary>
    public async void ShowProblem(string title)
    {
        if (!IsShown || root.XamlRoot is null) return;
        try
        {
            await new ContentDialog
            {
                XamlRoot = root.XamlRoot,
                RequestedTheme = builtLight ? ElementTheme.Light : ElementTheme.Dark,
                Title = title,
                CloseButtonText = texts[TextKeys.LogClose],
            }.ShowAsync();
        }
        catch (Exception e)
        {
            // Another dialog is open; that one stays.
            CrashLog.Write("dialog", e);
        }
    }

    private void Tick()
    {
        var now = DateTimeOffset.Now;
        screens[page].Tick(now);
        if (++seconds % 30 == 0)
        {
            LoadSidebar();
            sidebar.Render(model.State, now);
        }
    }

    private async void LoadSidebar()
    {
        try
        {
            sidebar.SetLoad(await data.LoadAsync());
        }
        catch (Exception e) when (e is Core.LocalApi.BackendException or OperationCanceledException)
        {
            // The curves stay empty until the next try.
        }
    }

    // MARK: Showing, hiding and closing

    public void ShowWindow()
    {
        if (!placed) Place();
        placed = true;
        AppWindow.Show(true);
        if (presenter.State == OverlappedPresenterState.Minimized) presenter.Restore(true);
        Activate();
        NativeMethods.SetForegroundWindow(handle);
        var wasShown = IsShown;
        IsShown = true;
        ticker.Start();
        Render();
        if (!wasShown)
        {
            screens[page].Reload();
            LoadSidebar();
        }
    }

    /// <summary>The saved place if a screen still shows it, else the default size in the middle of the main screen.</summary>
    private void Place()
    {
        var areas = DisplayArea.FindAll();
        var screensNow = new List<ScreenArea>();
        for (var i = 0; i < areas.Count; i++)
        {
            var w = areas[i].WorkArea;
            screensNow.Add(new ScreenArea(w.X, w.Y, w.Width, w.Height));
        }
        if (WindowPlacement.Fit(settings.Current.Window, screensNow) is { } saved)
        {
            AppWindow.MoveAndResize(new RectInt32(saved.X, saved.Y, saved.Width, saved.Height));
            if (saved.Maximized) presenter.Maximize();
            return;
        }
        var work = DisplayArea.Primary.WorkArea;
        var scale = Scale;
        var width = Math.Min((int)(DefaultWidth * scale), work.Width);
        var height = Math.Min((int)(DefaultHeight * scale), work.Height);
        AppWindow.MoveAndResize(new RectInt32(work.X + (work.Width - width) / 2, work.Y + (work.Height - height) / 2, width, height));
    }

    private void SavePlacement()
    {
        var bounds = restored ?? new RectInt32(AppWindow.Position.X, AppWindow.Position.Y, AppWindow.Size.Width, AppWindow.Size.Height);
        var maximized = presenter.State == OverlappedPresenterState.Maximized;
        settings.Update(s => s with { Window = new WindowBounds(bounds.X, bounds.Y, bounds.Width, bounds.Height, maximized) });
    }

    private void OnClosing(AppWindow sender, AppWindowClosingEventArgs e)
    {
        if (quitting) return;
        SavePlacement();
        if (settings.Current.CloseToTray)
        {
            e.Cancel = true;
            Hide();
            return;
        }
        e.Cancel = true;
        actions.Quit();
    }

    public void Hide()
    {
        IsShown = false;
        ticker.Stop();
        refreshSoon.Stop();
        screens[page].Leave();
        AppWindow.Hide();
    }

    /// <summary>Closes the window for good; only when the app quits.</summary>
    public void CloseForGood()
    {
        if (IsShown) SavePlacement();
        quitting = true;
        ticker.Stop();
        foreach (var screen in screens.Values) screen.Leave();
        Close();
    }
}
