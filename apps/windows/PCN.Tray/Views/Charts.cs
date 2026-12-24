using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using Microsoft.UI.Xaml.Media.Imaging;
using Microsoft.UI.Xaml.Shapes;
using PCN.Core.Display;
using PCN.Core.Models;
using Windows.Foundation;

namespace PCN.Tray.Views;

/// <summary>Compute time per hour, day, week or month; which devices computed is in the tooltip.</summary>
internal sealed class ComputeBars : Grid
{
    private const double ChartHeight = 132;

    public ComputeBars(ComputeChart chart, Palette palette, Texts texts, BarUnit unit)
    {
        RowDefinitions.Add(new RowDefinition { Height = Parts.Px(ChartHeight) });
        RowDefinitions.Add(new RowDefinition { Height = Parts.Auto });
        RowSpacing = 6;
        var baseline = Parts.Hairline(palette);
        baseline.VerticalAlignment = VerticalAlignment.Bottom;
        Children.Add(baseline.Span(Math.Max(1, chart.Bars.Count)));
        if (chart.Bars.Count == 0 || chart.Max <= TimeSpan.Zero)
        {
            var none = Parts.Text(texts[TextKeys.KpiNoJobs], 13, brush: palette.SecondaryText);
            none.HorizontalAlignment = HorizontalAlignment.Center;
            Children.Add(none.Span(Math.Max(1, chart.Bars.Count)));
        }
        var many = chart.Bars.Count > 24;
        for (var i = 0; i < chart.Bars.Count; i++)
        {
            ColumnDefinitions.Add(new ColumnDefinition { Width = Parts.Star });
            var bar = chart.Bars[i];
            if (bar.Total > TimeSpan.Zero)
            {
                var block = new Border
                {
                    Height = Math.Max(2, bar.Total / chart.Max * (ChartHeight - 8)),
                    VerticalAlignment = VerticalAlignment.Bottom,
                    HorizontalAlignment = HorizontalAlignment.Stretch,
                    MaxWidth = many ? 14 : 28,
                    Margin = new Thickness(many ? 1.5 : 4, 0, many ? 1.5 : 4, 1),
                    Background = palette.Accent,
                    CornerRadius = new CornerRadius(3, 3, 0, 0),
                }.At(i);
                ToolTipService.SetToolTip(block, texts.BarSpan(bar.Start, unit) + ": " +
                    string.Join(Texts.Separator, bar.Devices.Select(d => d.Device + " " + texts.Length(d.Time))));
                Children.Add(block);
            }

            var text = texts.BarLabel(bar.Start, unit);
            // Many bars leave no room to label each: the 1st and every 5th day; a day every third hour.
            var show = unit switch
            {
                BarUnit.Hour => i % 3 == 0,
                BarUnit.Day => chart.Bars.Count <= 10 || (int.TryParse(text, out var day) && (day == 1 || day % 5 == 0)),
                BarUnit.Week or BarUnit.Month => i % ((chart.Bars.Count - 1) / 12 + 1) == 0,
                _ => true,
            };
            var label = Parts.Text(show ? text : "", 12,
                brush: bar.IsCurrent ? palette.Text : palette.SecondaryText).At(i, 1);
            label.HorizontalAlignment = HorizontalAlignment.Center;
            label.TextTrimming = TextTrimming.None;
            Children.Add(label);
        }
    }
}

/// <summary>
/// Values of a device over time as lines; gaps where nothing was measured stay empty. The values
/// under the pointer are told to the card, which has the room for them.
/// </summary>
internal sealed class CurvesChart : Grid
{
    private const double PlotHeight = 132;
    private readonly DeviceCurves curves;
    private readonly IReadOnlyList<Curve> lines;
    private readonly IReadOnlyList<double> marks;
    private readonly double low, high;
    private readonly Palette palette;
    private readonly Texts texts;
    private readonly Canvas plot = new() { Height = PlotHeight };
    private readonly Canvas ticks = new() { Height = 16 };
    private readonly Rectangle pointer = new() { Width = 1, Height = PlotHeight, Visibility = Visibility.Collapsed };

    public CurvesChart(DeviceCurves curves, IReadOnlyList<Curve> lines, double low, IReadOnlyList<double> marks, Palette palette, Texts texts, string unit, Action<string?> tell)
    {
        (this.curves, this.lines, this.low, this.marks, this.palette, this.texts) = (curves, lines, low, marks, palette, texts);
        high = marks[^1];
        ColumnDefinitions.Add(new ColumnDefinition { Width = Parts.Auto });
        ColumnDefinitions.Add(new ColumnDefinition { Width = Parts.Star });
        RowDefinitions.Add(new RowDefinition { Height = Parts.Auto });
        RowDefinitions.Add(new RowDefinition { Height = Parts.Auto });
        ColumnSpacing = 10;
        RowSpacing = 6;
        var labels = new Grid { Height = PlotHeight };
        foreach (var mark in marks)
        {
            var label = Parts.Text(texts.SensorValue(unit, mark), 12, brush: palette.SecondaryText);
            label.HorizontalAlignment = HorizontalAlignment.Right;
            label.VerticalAlignment = VerticalAlignment.Top;
            // Centred on its line.
            label.Margin = new Thickness(0, Y(mark) - 8 * Ui.Scale, 0, -20);
            labels.Children.Add(label);
        }
        Children.Add(labels);
        plot.Background = palette.Clear;
        pointer.Fill = palette.SecondaryText;
        pointer.Opacity = 0.6;
        Children.Add(plot.At(1));
        Children.Add(ticks.At(1, 1));
        plot.SizeChanged += (_, _) => Layout();
        plot.PointerMoved += (_, e) =>
        {
            var step = (int)Math.Round(e.GetCurrentPoint(plot).Position.X / plot.ActualWidth * curves.Count);
            var tip = step >= 0 && step < curves.Count ? texts.CurveTip(curves, lines, step) : null;
            tell(tip);
            pointer.Visibility = tip is null ? Visibility.Collapsed : Visibility.Visible;
            Canvas.SetLeft(pointer, X(step));
        };
        plot.PointerExited += (_, _) =>
        {
            tell(null);
            pointer.Visibility = Visibility.Collapsed;
        };
    }

    private double X(double step) => step / curves.Count * plot.ActualWidth;

    private double Y(double value) => (1 - (Math.Clamp(value, low, high) - low) / (high - low)) * PlotHeight;

    private void Layout()
    {
        var width = plot.ActualWidth;
        if (width <= 0) return;
        plot.Children.Clear();
        foreach (var mark in marks)
        {
            var line = new Rectangle { Width = width, Height = 1, Fill = palette.Line };
            Canvas.SetTop(line, Y(mark));
            plot.Children.Add(line);
        }
        foreach (var line in lines)
        {
            Polyline? run = null;
            for (var i = 0; i < line.Points.Count; i++)
            {
                if (line.Points[i] is not { } value)
                {
                    run = null;
                    continue;
                }
                if (run is null)
                {
                    run = new Polyline { Stroke = palette.Series(line.Sensor), StrokeThickness = 1.6, StrokeLineJoin = PenLineJoin.Round };
                    plot.Children.Add(run);
                }
                run.Points.Add(new Point(X(i), Y(value)));
            }
        }
        // A single reading has no line to draw; show it as a short dash.
        foreach (var single in plot.Children.OfType<Polyline>().Where(l => l.Points.Count == 1))
            single.Points.Add(new Point(single.Points[0].X + 2, single.Points[0].Y));
        plot.Children.Add(pointer);

        ticks.Children.Clear();
        foreach (var tick in curves.Ticks)
        {
            var label = Parts.Text(texts.CurveTick(curves.Span, tick), 12, brush: palette.SecondaryText);
            label.TextTrimming = TextTrimming.None;
            label.Measure(new Size(double.PositiveInfinity, double.PositiveInfinity));
            var left = curves.Position(tick) * width - label.DesiredSize.Width / 2;
            // A tick at the very edge would stand half outside of the chart.
            if (left < 0 || left + label.DesiredSize.Width > width) continue;
            Canvas.SetLeft(label, left);
            ticks.Children.Add(label);
        }
    }

    public static StackPanel Legend(IReadOnlyList<Curve> lines, Palette palette, Texts texts)
    {
        var legend = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 14, VerticalAlignment = VerticalAlignment.Center };
        foreach (var line in lines)
            legend.Children.Add(Parts.Stack(6, Orientation.Horizontal, Parts.Dot(palette.Series(line.Sensor)), Parts.Text(texts.CurveName(line.Sensor), 12, brush: palette.SecondaryText)));
        return legend;
    }
}

/// <summary>A day's jobs: one row per device, one bar per job, jobs side by side above each other, and a line for now.</summary>
internal sealed class TimelineChart : Grid
{
    private const double RowHeight = 28;
    private const double LaneGap = 2;
    private readonly TimelineModel model;
    private readonly Palette palette;
    private readonly Texts texts;
    private readonly Action<Job>? open;
    private readonly List<(Canvas Track, TimelineRow Row)> tracks = [];
    private readonly Canvas overlay = new() { IsHitTestVisible = false };
    private readonly Canvas ticks = new() { Height = 16 };

    public TimelineChart(TimelineModel model, Palette palette, Texts texts, Action<Job>? open)
    {
        this.model = model;
        this.palette = palette;
        this.texts = texts;
        this.open = open;
        ColumnDefinitions.Add(new ColumnDefinition { Width = Parts.Auto });
        ColumnDefinitions.Add(new ColumnDefinition { Width = Parts.Star });
        ColumnSpacing = 12;
        RowSpacing = 6;
        for (var i = 0; i < model.Rows.Count; i++)
        {
            RowDefinitions.Add(new RowDefinition { Height = Parts.Px(RowHeight) });
            var row = model.Rows[i];
            var name = Parts.Mono(row.Device, 12, palette.SecondaryText).At(0, i);
            name.MaxWidth = 160 * Ui.Scale;
            Children.Add(name);
            var track = new Canvas { Height = RowHeight, Background = palette.Clear }.At(1, i);
            track.SizeChanged += (_, _) => Layout();
            tracks.Add((track, row));
            Children.Add(track);
        }
        RowDefinitions.Add(new RowDefinition { Height = Parts.Auto });
        Children.Add(ticks.At(1, model.Rows.Count));
        Grid.SetRowSpan(overlay.At(1), Math.Max(1, model.Rows.Count));
        Children.Add(overlay);
        SizeChanged += (_, _) => Layout();
    }

    private double X(DateTimeOffset t, double width)
    {
        var span = (model.End - model.Start).TotalSeconds;
        return span <= 0 ? 0 : Math.Clamp((t - model.Start).TotalSeconds / span, 0, 1) * width;
    }

    private void Layout()
    {
        var width = tracks.Count > 0 ? tracks[0].Track.ActualWidth : ticks.ActualWidth;
        if (width <= 0) return;
        foreach (var (track, row) in tracks)
        {
            track.Children.Clear();
            var lane = new Rectangle { Width = width, Height = 1, Fill = palette.Line };
            Canvas.SetTop(lane, RowHeight / 2);
            track.Children.Add(lane);
            foreach (var bar in row.Bars) AddBar(track, bar, width);
        }

        ticks.Children.Clear();
        overlay.Children.Clear();
        foreach (var tick in model.Ticks)
        {
            var label = Parts.Text(texts.TimeOfDay(tick), 12, brush: palette.SecondaryText);
            label.TextTrimming = TextTrimming.None;
            label.Measure(new Size(double.PositiveInfinity, double.PositiveInfinity));
            Canvas.SetLeft(label, Math.Clamp(X(tick, width) - label.DesiredSize.Width / 2, 0, Math.Max(0, width - label.DesiredSize.Width)));
            ticks.Children.Add(label);
        }
        if (model.Now is { } now)
        {
            var line = new Rectangle
            {
                Width = 1.5,
                Height = Math.Max(0, tracks.Count * (RowHeight + RowSpacing) - RowSpacing),
                Fill = palette.SecondaryText,
            };
            Canvas.SetLeft(line, X(now, width) - 0.75);
            overlay.Children.Add(line);
        }
    }

    private void AddBar(Canvas track, TimelineBar bar, double width)
    {
        // What is over is grey, what runs or failed stands out.
        var color = palette.For(Marks.Of(bar.Job.State));
        var height = bar.Lanes switch { 1 => 14.0, 2 => 7, _ => 6 };
        var top = (RowHeight - bar.Lanes * height - (bar.Lanes - 1) * LaneGap) / 2 + bar.Lane * (height + LaneGap);
        var radius = bar.Lanes == 1 ? 3 : 2;
        var left = X(bar.Start, width);
        var right = Math.Max(left + 3, X(bar.End, width));
        var block = new Border
        {
            Width = right - left,
            Height = height,
            CornerRadius = new CornerRadius(radius),
            Background = color,
            Opacity = bar.Job.State == JobState.Cancelled ? 0.45 : 1,
        };
        Canvas.SetLeft(block, left);
        Canvas.SetTop(block, top);
        var tip = Texts.JobName(bar.Job) + "\n" + texts.TimeOfDay(bar.Start) + " – " +
            (bar.Job.State.IsActive() ? "" : texts.TimeOfDay(bar.End) + Texts.Separator) + texts.StateName(bar.Job.State);
        ToolTipService.SetToolTip(block, tip);
        if (open is not null) block.Tapped += (_, _) => open(bar.Job);
        track.Children.Add(block);

        if (bar.ExpectedEnd is { } expected)
        {
            // The rest of a running job's forecast: a faint fill with a dashed edge.
            var start = right;
            var rest = new Rectangle
            {
                Width = Math.Max(0, X(expected, width) - start),
                Height = height,
                RadiusX = radius,
                RadiusY = radius,
                Fill = color,
                Opacity = 0.3,
                Stroke = color,
                StrokeThickness = 1,
                StrokeDashArray = [2, 2],
            };
            Canvas.SetLeft(rest, start);
            Canvas.SetTop(rest, top);
            track.Children.Add(rest);
        }
    }
}

/// <summary>The app icon, small, for the title bar.</summary>
internal static class LogoMark
{
    public static Image Create(double size) => new()
    {
        Width = size,
        Height = size,
        VerticalAlignment = VerticalAlignment.Center,
        // Decoded at the size it is shown at, on a screen of any scale.
        Source = new BitmapImage(new Uri("ms-appx:///Assets/AppIcon.png")) { DecodePixelType = DecodePixelType.Logical, DecodePixelWidth = (int)size },
    };
}
