using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using PCN.Core.Display;
using PCN.Core.Models;
using PCN.Core.State;
using PCN.Core.Settings;
using PCN.Tray.Services;

namespace PCN.Tray.Views;

/// <summary>What the controls ask the app to do.</summary>
internal interface IFlyoutActions
{
    void SetPause(PauseMode mode);
    void Wake(string device);
    void SetNotifications(bool enabled);
    void SetOpenAtSignIn(bool enabled);
    void Quit();
}

/// <summary>"Pause this PC" with its two modes, and "Wake".</summary>
internal sealed class ControlsView : StackPanel
{
    private readonly Palette palette;
    private readonly SettingsService settings;
    private readonly IFlyoutActions actions;
    private readonly ToggleSwitch pauseSwitch;
    private readonly TextBlock pauseHint;
    private readonly RadioButton now;
    private readonly RadioButton afterJob;
    private readonly Grid whenRow;
    private readonly Button wakeButton;
    private readonly TextBlock wakeTitle;
    private readonly TextBlock wakeHint;
    private NetworkState? state;
    private string? wakeTarget;
    private bool updating;

    public ControlsView(Palette palette, Texts texts, SettingsService settings, IFlyoutActions actions)
    {
        this.palette = palette;
        this.settings = settings;
        this.actions = actions;
        Padding = new Thickness(0, 2, 0, 2);

        // Pause this PC                                    [switch]
        var pauseRow = Parts.Columns(Parts.Star, Parts.Auto);
        pauseRow.Margin = new Thickness(Metrics.Inset, 4, Metrics.Inset, 0);
        var pauseText = new StackPanel { VerticalAlignment = VerticalAlignment.Center, Spacing = 1 };
        pauseText.Children.Add(Parts.Text(texts[TextKeys.PauseThisPc]));
        pauseHint = Parts.Wrapping("", 12, palette.SecondaryText);
        pauseText.Children.Add(pauseHint);
        pauseRow.Children.Add(pauseText);
        pauseSwitch = new ToggleSwitch
        {
            OnContent = "",
            OffContent = "",
            MinWidth = 0,
            HorizontalAlignment = HorizontalAlignment.Right,
        }.At(1);
        Microsoft.UI.Xaml.Automation.AutomationProperties.SetName(pauseSwitch, texts[TextKeys.PauseThisPc]);
        pauseSwitch.Toggled += OnPauseToggled;
        pauseRow.Children.Add(pauseSwitch);
        Children.Add(pauseRow);

        // When                      (o) Now  (o) After current job
        whenRow = Parts.Columns(Parts.Auto, Parts.Star);
        whenRow.Margin = new Thickness(Metrics.Inset, 0, Metrics.Inset, 4);
        whenRow.Children.Add(Parts.Text(texts[TextKeys.When], 12, brush: palette.SecondaryText));
        now = Choice(texts[TextKeys.PauseNow]);
        afterJob = Choice(texts[TextKeys.PauseAfterJob]);
        var choices = new StackPanel { Orientation = Orientation.Horizontal, HorizontalAlignment = HorizontalAlignment.Right, Spacing = 4 }.At(1);
        choices.Children.Add(now);
        choices.Children.Add(afterJob);
        whenRow.Children.Add(choices);
        Children.Add(whenRow);

        // (power) Wake workstation
        //         workstation is asleep.
        wakeTitle = Parts.Text();
        wakeHint = Parts.Wrapping("", 12, palette.SecondaryText);
        var wakeText = new StackPanel { VerticalAlignment = VerticalAlignment.Center, Spacing = 1 }.At(1);
        wakeText.Children.Add(wakeTitle);
        wakeText.Children.Add(wakeHint);
        var wakeContent = Parts.Columns(Parts.Auto, Parts.Star);
        wakeContent.ColumnSpacing = 12;
        wakeContent.Children.Add(Parts.Badge(Parts.Glyph(Glyphs.Power, 16, palette.SecondaryText), palette).At(0));
        wakeContent.Children.Add(wakeText);
        wakeButton = MenuRow(wakeContent);
        wakeButton.Click += (_, _) =>
        {
            if (wakeTarget is { } target) actions.Wake(target);
        };
        Children.Add(wakeButton);
    }

    private RadioButton Choice(string label)
    {
        var choice = new RadioButton
        {
            Content = label,
            GroupName = "pause-when",
            MinWidth = 0,
            Padding = new Thickness(6, 0, 0, 0),
            Margin = new Thickness(8, 0, 0, 0),
            FontSize = 12,
        };
        choice.Checked += OnChoiceChecked;
        return choice;
    }

    /// <summary>A full-width, flat button that highlights under the pointer, like a menu item.</summary>
    internal static Button MenuRow(UIElement content) => new()
    {
        Content = content,
        HorizontalAlignment = HorizontalAlignment.Stretch,
        HorizontalContentAlignment = HorizontalAlignment.Stretch,
        Background = new SolidColorBrush(Microsoft.UI.Colors.Transparent),
        BorderThickness = new Thickness(0),
        Padding = new Thickness(Metrics.Inset - 6, 6, Metrics.Inset - 6, 6),
        Margin = new Thickness(6, 0, 6, 0),
        CornerRadius = new CornerRadius(4),
    };

    public void Update(NetworkState state, Texts texts, DateTimeOffset now)
    {
        this.state = state;
        updating = true;
        try
        {
            var paused = state.Paused;
            var available = state.HubReachable && state.ThisDeviceName is not null;
            pauseSwitch.IsEnabled = available && state.PauseRequest.Kind != ActionKind.Sending;
            pauseSwitch.IsOn = paused.IsPaused();
            var shown = paused.IsPaused() ? paused : settings.Current.PauseChoice;
            this.now.IsChecked = shown == PauseMode.Now;
            afterJob.IsChecked = shown == PauseMode.AfterJob;
            this.now.IsEnabled = afterJob.IsEnabled = available;
            whenRow.Opacity = available ? 1 : 0.5;

            var hint = texts.PauseHint(state);
            pauseHint.Text = hint ?? "";
            pauseHint.Visibility = hint is null ? Visibility.Collapsed : Visibility.Visible;
            pauseHint.Foreground = state.PauseRequest.Kind == ActionKind.Failed ? palette.Blocked : palette.SecondaryText;

            var target = state.WakeTarget(settings.Current.WakeTarget);
            wakeTarget = target?.Name;
            wakeTitle.Text = texts.WakeTitle(target);
            wakeHint.Text = texts.WakeHint(state, target, now);
            wakeButton.IsEnabled = state.CanWake(target, now);
        }
        finally
        {
            updating = false;
        }
    }

    private void OnPauseToggled(object sender, RoutedEventArgs e)
    {
        if (updating || state is null) return;
        actions.SetPause(pauseSwitch.IsOn ? settings.Current.PauseChoice : PauseMode.Off);
    }

    private void OnChoiceChecked(object sender, RoutedEventArgs e)
    {
        if (updating || state is null) return;
        var mode = ReferenceEquals(sender, now) ? PauseMode.Now : PauseMode.AfterJob;
        settings.Update(s => s with { PauseChoice = mode });
        if (state.Paused.IsPaused() && state.Paused != mode) actions.SetPause(mode);
    }
}

/// <summary>Settings (folded away by default) and Quit, styled like the last items of a menu.</summary>
internal sealed class FooterView : StackPanel
{
    private readonly Palette palette;
    private readonly SettingsService settings;
    private readonly JobNotifier notifier;
    private readonly FontIcon chevron;
    private readonly StackPanel panel;
    private readonly ToggleSwitch notifications;
    private readonly TextBlock notificationsDetail;
    private readonly ToggleSwitch openAtSignIn;
    private readonly Grid wakeTargetRow;
    private readonly ComboBox wakeTargets;
    private readonly TextBlock agentInfo;
    private readonly Texts texts;
    private bool updating;

    public FooterView(Palette palette, Texts texts, SettingsService settings, JobNotifier notifier, IFlyoutActions actions)
    {
        this.palette = palette;
        this.texts = texts;
        this.settings = settings;
        this.notifier = notifier;
        Padding = new Thickness(0, 0, 0, 6);

        // Settings                                              v
        var settingsLine = Parts.Columns(Parts.Star, Parts.Auto);
        settingsLine.Children.Add(Parts.Text(texts[TextKeys.Settings]));
        chevron = Parts.Glyph(Glyphs.ChevronDown, 10, palette.TertiaryText).At(1);
        settingsLine.Children.Add(chevron);
        var settingsButton = ControlsView.MenuRow(settingsLine);
        settingsButton.Click += (_, _) => Expanded = !Expanded;
        Children.Add(settingsButton);

        panel = new StackPanel { Spacing = 10, Padding = new Thickness(Metrics.Inset, 4, Metrics.Inset, 8), Visibility = Visibility.Collapsed };

        notifications = Switch(texts[TextKeys.Notifications]);
        notifications.Toggled += (_, _) =>
        {
            if (!updating) actions.SetNotifications(notifications.IsOn);
        };
        notificationsDetail = Parts.Wrapping("", 12, palette.SecondaryText);
        panel.Children.Add(SettingRow(texts[TextKeys.Notifications], notificationsDetail, notifications));

        openAtSignIn = Switch(texts[TextKeys.OpenAtSignIn]);
        openAtSignIn.Toggled += (_, _) =>
        {
            if (!updating) actions.SetOpenAtSignIn(openAtSignIn.IsOn);
        };
        panel.Children.Add(SettingRow(texts[TextKeys.OpenAtSignIn],
            Parts.Wrapping(texts[TextKeys.OpenAtSignInDetail], 12, palette.SecondaryText), openAtSignIn));

        wakeTargets = new ComboBox { MinWidth = 140, HorizontalAlignment = HorizontalAlignment.Right, VerticalAlignment = VerticalAlignment.Center };
        Microsoft.UI.Xaml.Automation.AutomationProperties.SetName(wakeTargets, texts[TextKeys.DeviceToWake]);
        wakeTargets.SelectionChanged += (_, _) =>
        {
            if (!updating && wakeTargets.SelectedItem is string name) settings.Update(s => s with { WakeTarget = name });
        };
        wakeTargetRow = SettingRow(texts[TextKeys.DeviceToWake], null, wakeTargets);
        panel.Children.Add(wakeTargetRow);

        agentInfo = Parts.Wrapping("", 12, palette.TertiaryText);
        panel.Children.Add(agentInfo);
        Children.Add(panel);

        Children.Add(Parts.Divider(palette));

        var quitLine = Parts.Columns(Parts.Star, Parts.Auto);
        quitLine.Children.Add(Parts.Text(texts[TextKeys.Quit]));
        var quit = ControlsView.MenuRow(quitLine);
        quit.Click += (_, _) => actions.Quit();
        Children.Add(quit);
    }

    private bool Expanded
    {
        get => panel.Visibility == Visibility.Visible;
        set
        {
            panel.Visibility = value ? Visibility.Visible : Visibility.Collapsed;
            chevron.Glyph = value ? Glyphs.ChevronUp : Glyphs.ChevronDown;
            ExpandedChanged?.Invoke(this, EventArgs.Empty);
        }
    }

    /// <summary>The window fits its height to the content when settings open or close.</summary>
    public event EventHandler? ExpandedChanged;

    public void Collapse()
    {
        if (Expanded) Expanded = false;
    }

    private static ToggleSwitch Switch(string name)
    {
        var toggle = new ToggleSwitch { OnContent = "", OffContent = "", MinWidth = 0, HorizontalAlignment = HorizontalAlignment.Right };
        Microsoft.UI.Xaml.Automation.AutomationProperties.SetName(toggle, name);
        return toggle;
    }

    private static Grid SettingRow(string title, TextBlock? detail, FrameworkElement control)
    {
        var row = Parts.Columns(Parts.Star, Parts.Auto);
        row.ColumnSpacing = 12;
        var text = new StackPanel { VerticalAlignment = VerticalAlignment.Center, Spacing = 1 };
        text.Children.Add(Parts.Text(title));
        if (detail is not null) text.Children.Add(detail);
        row.Children.Add(text);
        row.Children.Add(control.At(1));
        return row;
    }

    public void Update(NetworkState state)
    {
        updating = true;
        try
        {
            var availability = notifier.Availability;
            notifications.IsEnabled = availability == NotificationAvailability.Available;
            notifications.IsOn = settings.Current.NotifyOnFinish && availability == NotificationAvailability.Available;
            notificationsDetail.Text = availability switch
            {
                NotificationAvailability.TurnedOff => texts[TextKeys.NotificationsOff],
                NotificationAvailability.Unavailable => texts[TextKeys.NotificationsUnavailable],
                _ => texts[TextKeys.NotificationsDetail],
            };

            openAtSignIn.IsOn = LoginItem.IsEnabled;

            var candidates = state.WakeCandidates.Select(d => d.Name).ToList();
            wakeTargetRow.Visibility = candidates.Count > 1 ? Visibility.Visible : Visibility.Collapsed;
            if (!wakeTargets.Items.Cast<object>().Select(o => o as string).SequenceEqual(candidates))
            {
                wakeTargets.Items.Clear();
                foreach (var name in candidates) wakeTargets.Items.Add(name);
            }
            wakeTargets.SelectedItem = state.WakeTarget(settings.Current.WakeTarget)?.Name;

            agentInfo.Text = state.ThisDevice is { } me && state.Connection == ConnectionState.Connected ? texts.AgentInfo(me) : "";
            agentInfo.Visibility = agentInfo.Text.Length > 0 ? Visibility.Visible : Visibility.Collapsed;
        }
        finally
        {
            updating = false;
        }
    }
}
