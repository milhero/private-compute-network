using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;

namespace PCN.Tray.Views;

/// <summary>
/// How far a job is, in the accent on a quiet track. Drawn by hand: the system's ProgressBar plays
/// its slide again with every new value and for every new bar, so with a value each second it kept
/// running up from the left. This one is simply as long as the job is far. Without a forecast the
/// system's moving bar says that something is going on.
/// </summary>
internal sealed class JobProgress : Grid
{
    private const double Thick = 6;
    private readonly Border track;
    private readonly Border fill;
    private readonly ProgressBar moving;
    private double? share;

    public JobProgress(Palette palette)
    {
        VerticalAlignment = VerticalAlignment.Center;
        track = new Border { Height = Thick, CornerRadius = new CornerRadius(Thick / 2), Background = palette.Selection };
        fill = new Border
        {
            Height = Thick,
            CornerRadius = new CornerRadius(Thick / 2),
            Background = palette.Accent,
            HorizontalAlignment = HorizontalAlignment.Left,
            Width = Thick,
        };
        moving = new ProgressBar { VerticalAlignment = VerticalAlignment.Center, Foreground = palette.Accent };
        Children.Add(track);
        Children.Add(fill);
        Children.Add(moving);
        track.SizeChanged += (_, _) => Fit();
        Show(null);
    }

    /// <param name="value">From 0 to 1, or null when nobody knows how long the job takes.</param>
    public void Show(double? value)
    {
        share = value;
        var known = value is not null;
        track.Visibility = fill.Visibility = known ? Visibility.Visible : Visibility.Collapsed;
        moving.Visibility = known ? Visibility.Collapsed : Visibility.Visible;
        moving.IsIndeterminate = !known;
        Fit();
    }

    private void Fit()
    {
        if (share is { } s && track.ActualWidth > 0) fill.Width = Math.Max(Thick, track.ActualWidth * Math.Clamp(s, 0, 1));
    }
}
