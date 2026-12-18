using Microsoft.UI.Composition.SystemBackdrops;
using Microsoft.UI.Dispatching;
using Microsoft.UI.Windowing;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using PCN.Core.Display;
using PCN.Core.State;
using PCN.Tray.Services;
using PCN.Tray.Views;
using Windows.Foundation;
using Windows.Graphics;

namespace PCN.Tray;

/// <summary>
/// The window that opens from the tray icon: a small, borderless Mica panel in the corner above the
/// taskbar, built in code. It hides when it loses focus, on Escape and on Alt+F4, and only closes for
/// good when the app quits.
/// </summary>
internal sealed class FlyoutWindow : Window
{
    private static readonly TimeSpan ReopenGuard = TimeSpan.FromMilliseconds(300);

    private readonly NetworkModel model;
    private readonly Texts texts;
    private readonly SettingsService settings;
    private readonly JobNotifier notifier;
    private readonly IFlyoutActions actions;
    private readonly Grid root = new();
    private readonly ScrollViewer scroller = new()
    {
        VerticalScrollBarVisibility = ScrollBarVisibility.Auto,
        HorizontalScrollBarVisibility = ScrollBarVisibility.Disabled,
        // Focusable, so Escape reaches the window as soon as it opens.
        IsTabStop = true,
        UseSystemFocusVisuals = false,
    };
    private readonly DispatcherQueueTimer ticker;
    private readonly nint handle;

    private HeaderView header = null!;
    private FrameworkElement lists = null!;
    private DevicesView devices = null!;
    private JobsView jobs = null!;
    private ControlsView controls = null!;
    private FooterView footer = null!;
    private StackPanel stack = null!;
    private readonly List<FrameworkElement> connectedOnly = [];

    private bool visible;
    private bool quitting;
    private bool openedNearCursor;
    private NativeMethods.Point anchor;
    private RectInt32 placed;
    private DateTimeOffset hiddenByFocusLoss = DateTimeOffset.MinValue;

    public FlyoutWindow(NetworkModel model, Texts texts, SettingsService settings, JobNotifier notifier, IFlyoutActions actions)
    {
        this.model = model;
        this.texts = texts;
        this.settings = settings;
        this.notifier = notifier;
        this.actions = actions;
        handle = WinRT.Interop.WindowNative.GetWindowHandle(this);

        Title = texts[TextKeys.AppName];
        if (MicaController.IsSupported())
            SystemBackdrop = new MicaBackdrop { Kind = MicaKind.Base };
        else if (Application.Current.Resources.TryGetValue("SolidBackgroundFillColorBaseBrush", out var solid) && solid is Brush brush)
            root.Background = brush; // Windows 10: no Mica, a plain theme background instead.
        root.Children.Add(scroller);
        Content = root;
        root.ActualThemeChanged += (_, _) => Build();
        root.KeyDown += (_, e) =>
        {
            if (e.Key == Windows.System.VirtualKey.Escape) HideFlyout();
        };

        var presenter = OverlappedPresenter.Create();
        presenter.IsResizable = false;
        presenter.IsMaximizable = false;
        presenter.IsMinimizable = false;
        presenter.IsAlwaysOnTop = true;
        presenter.SetBorderAndTitleBar(hasBorder: true, hasTitleBar: false);
        AppWindow.SetPresenter(presenter);
        AppWindow.IsShownInSwitchers = false;
        var icon = Path.Combine(AppContext.BaseDirectory, "Assets", "AppIcon.ico");
        if (File.Exists(icon)) AppWindow.SetIcon(icon);
        AppWindow.Closing += (_, e) =>
        {
            if (quitting) return;
            e.Cancel = true;
            HideFlyout();
        };
        Activated += (_, e) =>
        {
            if (e.WindowActivationState == WindowActivationState.Deactivated && visible && !PopupOpen())
            {
                hiddenByFocusLoss = DateTimeOffset.UtcNow;
                HideFlyout();
            }
        };

        var corner = NativeMethods.DwmCornerRound;
        _ = NativeMethods.DwmSetWindowAttribute(handle, NativeMethods.DwmWindowCornerPreference, ref corner, sizeof(int));

        ticker = DispatcherQueue.CreateTimer();
        ticker.Interval = TimeSpan.FromSeconds(1);
        // Clocks and "last seen" times move on while the window is open.
        ticker.Tick += (_, _) => CrashLog.Guard("clock", () => Render(onlyTimes: true))();

        Build();
    }

    public bool IsOpen => visible;

    // MARK: Showing and hiding

    /// <summary>Opens or closes the window; for clicks on the tray icon.</summary>
    public void Toggle()
    {
        if (visible)
        {
            HideFlyout();
            return;
        }
        // Clicking the icon while the window is open first takes the focus away, which already
        // hid it; that click must not open it again.
        if (DateTimeOffset.UtcNow - hiddenByFocusLoss < ReopenGuard) return;
        ShowFlyout(nearCursor: true);
    }

    public void ShowFlyout(bool nearCursor)
    {
        openedNearCursor = nearCursor;
        NativeMethods.GetCursorPos(out anchor);
        placed = default;
        visible = true;
        Render();
        Place();
        Activate();
        AppWindow.Show(true);
        NativeMethods.SetForegroundWindow(handle);
        scroller.Focus(FocusState.Programmatic);
        // The first layout pass only happens once the window is shown; fit again after it.
        placed = default;
        DispatcherQueue.TryEnqueue(DispatcherQueuePriority.Low, CrashLog.Guard("place", Place));
        ticker.Start();
    }

    public void HideFlyout()
    {
        if (!visible) return;
        visible = false;
        ticker.Stop();
        footer.Collapse();
        AppWindow.Hide();
    }

    /// <summary>Closes the window for good; only when the app quits.</summary>
    public void CloseForGood()
    {
        quitting = true;
        ticker.Stop();
        Close();
    }

    /// <summary>A drop-down (e.g. the device picker) may take the focus; that must not close the window.</summary>
    private bool PopupOpen() =>
        root.XamlRoot is { } xamlRoot && VisualTreeHelper.GetOpenPopupsForXamlRoot(xamlRoot).Count > 0;

    // MARK: Content

    /// <summary>Creates the sections for the current light or dark theme.</summary>
    private void Build()
    {
        var palette = Palette.For(root.ActualTheme);
        header = new HeaderView(palette);
        devices = new DevicesView(palette, texts);
        jobs = new JobsView(palette, texts);
        controls = new ControlsView(palette, texts, settings, actions);
        footer = new FooterView(palette, texts, settings, notifier, actions);
        footer.ExpandedChanged += (_, _) => DispatcherQueue.TryEnqueue(DispatcherQueuePriority.Low, CrashLog.Guard("place", Place));

        var listPanel = new StackPanel { Padding = new Thickness(0, 0, 0, 4) };
        listPanel.Children.Add(devices);
        listPanel.Children.Add(jobs);
        lists = listPanel;

        connectedOnly.Clear();
        var dividerAfterHeader = Parts.Divider(palette);
        var dividerAfterLists = Parts.Divider(palette);
        connectedOnly.AddRange(new FrameworkElement[] { dividerAfterHeader, lists, dividerAfterLists, controls });

        stack = new StackPanel();
        foreach (var part in new FrameworkElement[] { header, dividerAfterHeader, lists, dividerAfterLists, controls, Parts.Divider(palette), footer })
            stack.Children.Add(part);

        scroller.Content = stack;
        Render();
    }

    /// <summary>Shows the model's current state. Called on the UI thread.</summary>
    public void Render() => Render(onlyTimes: false);

    private void Render(bool onlyTimes)
    {
        var state = model.State;
        var now = DateTimeOffset.Now;
        var connected = state.Connection == ConnectionState.Connected;
        if (!onlyTimes)
        {
            header.Update(state, texts);
            foreach (var part in connectedOnly) part.Visibility = connected ? Visibility.Visible : Visibility.Collapsed;
            footer.Update(state);
        }
        if (connected)
        {
            devices.Update(state, texts, now);
            jobs.Update(state, texts, now);
            controls.Update(state, texts, now);
            // Without the hub the lists are a last known state; dimming says so without words.
            lists.Opacity = state.HubReachable ? 1 : 0.5;
        }

        if (visible) DispatcherQueue.TryEnqueue(DispatcherQueuePriority.Low, CrashLog.Guard("place", Place));
    }

    // MARK: Size and position

    /// <summary>
    /// Fits the height to the content and puts the window in the corner next to the taskbar, on the
    /// screen with the pointer (above the icon when opened from it).
    /// </summary>
    private void Place()
    {
        if (!visible) return;
        var cursor = anchor;
        var area = DisplayArea.GetFromPoint(new PointInt32(cursor.X, cursor.Y), DisplayAreaFallback.Nearest);
        var work = area.WorkArea;
        var outer = area.OuterBounds;
        var scale = ScaleAt(cursor);

        stack.Measure(new Size(Metrics.Width, double.PositiveInfinity));
        var margin = (int)Math.Round(12 * scale);
        var width = (int)Math.Ceiling(Metrics.Width * scale);
        var wanted = Math.Max(stack.DesiredSize.Height, 120);
        var height = Math.Min((int)Math.Ceiling(wanted * scale), work.Height - 2 * margin);

        var right = work.X + work.Width - width - margin;
        var bottom = work.Y + work.Height - height - margin;
        int x, y;
        if (work.Y > outer.Y)
        {
            // Taskbar at the top.
            x = AlongTaskbar(cursor.X, width, work.X + margin, right);
            y = work.Y + margin;
        }
        else if (work.X > outer.X)
        {
            // Taskbar on the left.
            x = work.X + margin;
            y = bottom;
        }
        else if (work.Width < outer.Width)
        {
            // Taskbar on the right.
            x = right;
            y = bottom;
        }
        else
        {
            x = AlongTaskbar(cursor.X, width, work.X + margin, right);
            y = bottom;
        }
        var rect = new RectInt32(x, y, width, height);
        if (rect.Equals(placed)) return;
        placed = rect;
        AppWindow.MoveAndResize(rect);
    }

    /// <summary>Centres the window over the icon that was clicked, else keeps it in the corner.</summary>
    private int AlongTaskbar(int cursorX, int width, int min, int max) =>
        openedNearCursor ? Math.Clamp(cursorX - width / 2, min, Math.Max(min, max)) : max;

    private double ScaleAt(NativeMethods.Point point)
    {
        var monitor = NativeMethods.MonitorFromPoint(point, NativeMethods.MonitorDefaultToNearest);
        if (monitor != 0 && NativeMethods.GetDpiForMonitor(monitor, NativeMethods.EffectiveDpi, out var dpi, out _) >= 0 && dpi > 0)
            return dpi / 96.0;
        var windowDpi = NativeMethods.GetDpiForWindow(handle);
        return windowDpi > 0 ? windowDpi / 96.0 : 1.0;
    }
}
