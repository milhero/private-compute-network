using System.Runtime.InteropServices;
using Microsoft.Windows.AppNotifications;
using Microsoft.Windows.AppNotifications.Builder;
using PCN.Core.Display;
using PCN.Core.Models;

namespace PCN.Tray.Services;

public enum NotificationAvailability
{
    Available,
    /// <summary>Switched off for this app, or for all apps, in Windows settings.</summary>
    TurnedOff,
    /// <summary>Not supported here, or registration failed.</summary>
    Unavailable,
}

/// <summary>
/// Windows notifications for jobs that finish or fail, through the Windows App SDK. Clicking one
/// opens the app's window. Failures make a sound, successes arrive quietly.
/// </summary>
internal sealed class JobNotifier(Texts texts, Func<JobState, bool> isEnabled)
{
    /// <summary>The words of the notifications; replaced when the user picks another language.</summary>
    public Texts Texts { get; set; } = texts;

    private bool registered;

    /// <summary>A notification was clicked. Raised on a background thread.</summary>
    public event EventHandler? Invoked;

    /// <summary>Registers for clicks. For an unpackaged app this also sets the name and icon Windows shows.</summary>
    public void Register()
    {
        try
        {
            if (!AppNotificationManager.IsSupported()) return;
            var manager = AppNotificationManager.Default;
            // The handler must be in place before Register, or a click that started the app is lost.
            manager.NotificationInvoked += (_, _) => Invoked?.Invoke(this, EventArgs.Empty);
            var icon = Path.Combine(AppContext.BaseDirectory, "Assets", "AppIcon.png");
            if (File.Exists(icon)) manager.Register(Texts[TextKeys.AppName], new Uri(icon));
            else manager.Register();
            registered = true;
        }
        catch (Exception e) when (e is COMException or InvalidOperationException or UnauthorizedAccessException)
        {
            registered = false;
        }
    }

    /// <summary>Hands clicks on notifications back to Windows when the app quits.</summary>
    public void Unregister()
    {
        if (!registered) return;
        try
        {
            AppNotificationManager.Default.Unregister();
        }
        catch (COMException)
        {
        }
        registered = false;
    }

    public NotificationAvailability Availability
    {
        get
        {
            if (!registered) return NotificationAvailability.Unavailable;
            try
            {
                return AppNotificationManager.Default.Setting switch
                {
                    AppNotificationSetting.Enabled => NotificationAvailability.Available,
                    AppNotificationSetting.Unsupported => NotificationAvailability.Unavailable,
                    _ => NotificationAvailability.TurnedOff,
                };
            }
            catch (COMException)
            {
                return NotificationAvailability.Unavailable;
            }
        }
    }

    /// <summary>Shows the outcome of a job, if the user wants notifications. Safe to call from any thread.</summary>
    public void Show(Job job)
    {
        if (!registered || !isEnabled(job.State)) return;
        var (title, body) = Texts.Notification(job, DateTimeOffset.Now);
        var builder = new AppNotificationBuilder()
            .AddArgument("action", "open")
            .AddArgument("job", job.Id)
            .AddText(title);
        if (body.Length > 0) builder.AddText(body);
        if (!job.State.IsFailure()) builder.MuteAudio();

        try
        {
            var notification = builder.BuildNotification();
            notification.Group = "jobs";
            notification.Tag = job.Id.Length <= 64 ? job.Id : job.Id[..64];
            AppNotificationManager.Default.Show(notification);
        }
        catch (COMException)
        {
            // Notifications are a courtesy; a failure here must not disturb the app.
        }
    }
}
