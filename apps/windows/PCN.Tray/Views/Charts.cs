using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using Microsoft.UI.Xaml.Shapes;
using PCN.Core.Display;
using PCN.Core.Models;
using Windows.Foundation;

namespace PCN.Tray.Views;

/// <summary>Compute time per bucket, one stacked segment per device in its colour.</summary>
internal sealed class StackedBars : Grid
{
    private const double ChartHeight = 132;

    public StackedBars(ComputeChart chart, Palette palette, Texts texts, BarUnit unit)
    {
        RowDefinitions.Add(new RowDefinition { Height = Parts.Px(ChartHeight) });
        RowDefinitions.Add(new RowDefinition { Height = Parts.Auto });
        RowSpacing = 6;
        var baseline = Parts.Hairline(palette);
        baseline.VerticalAlignment = VerticalAlignment.Bottom;
        Children.Add(baseline.Span(Math.Max(1, chart.Bars.Count)));
        if (chart.Bars.Count == 0 || chart.Max <= TimeSpan.Zero)
        {
            var none = Parts.Text(texts[TextKeys.KpiNoJobs], 12.5, brush: palette.TertiaryText);
            none.HorizontalAlignment = HorizontalAlignment.Center;
            Children.Add(none.Span(Math.Max(1, chart.Bars.Count)));
        }
        var many = chart.Bars.Count > 24;
        for (var i = 0; i < chart.Bars.Count; i++)
        {
            ColumnDefinitions.Add(new ColumnDefinition { Width = Parts.Star });
            var bar = chart.Bars[i];
            var stack = new StackPanel
            {
                VerticalAlignment = VerticalAlignment.Bottom,
                HorizontalAlignment = HorizontalAlignment.Stretch,
                MaxWidth = many ? 14 : 28,
                Margin = new Thickness(many ? 1.5 : 4, 0, many ? 1.5 : 4, 1),
            }.At(i);
            var segments = bar.Segments.Reverse().ToList();
            for (var s = 0; s < segments.Count; s++)
            {
                var segment = segments[s];
                stack.Children.Add(new Border
                {
                    Height = Math.Max(1.5, segment.Time / chart.Max * (ChartHeight - 8)),
                    Background = palette.Device(segment.Color, segment.Device),
                    CornerRadius = s == 0 ? new CornerRadius(3, 3, 0, 0) : new CornerRadius(0),
                });
            }
            if (bar.Segments.Count > 0)
            {
                var tip = texts.BarSpan(bar.Start, unit) + ": " +
                    string.Join(" · ", bar.Segments.Select(seg => seg.Device + " " + texts.Length(seg.Time)));
                ToolTipService.SetToolTip(stack, tip);
            }
            Children.Add(stack);

            var text = texts.BarLabel(bar.Start, unit);
            // Many bars leave no room to label each: the 1st and every 5th day; a day every third hour.
            var show = unit switch
            {
                BarUnit.Hour => i % 3 == 0,
                BarUnit.Day => chart.Bars.Count <= 10 || (int.TryParse(text, out var day) && (day == 1 || day % 5 == 0)),
                BarUnit.Week or BarUnit.Month => i % ((chart.Bars.Count - 1) / 12 + 1) == 0,
                _ => true,
            };
            var label = Parts.Text(show ? text : "", 11.5,
                brush: bar.IsCurrent ? palette.Text : palette.TertiaryText).At(i, 1);
            label.HorizontalAlignment = HorizontalAlignment.Center;
            label.TextTrimming = TextTrimming.None;
            Children.Add(label);
        }
    }

    /// <summary>The devices in the chart, as coloured dots with names.</summary>
    public static StackPanel Legend(ComputeChart chart, Palette palette)
    {
        var legend = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 14, VerticalAlignment = VerticalAlignment.Center };
        foreach (var device in chart.Bars.SelectMany(b => b.Segments).GroupBy(s => s.Device).Select(g => g.First()))
        {
            var item = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 6 };
            item.Children.Add(Parts.Dot(palette.Device(device.Color, device.Device)));
            var name = Parts.Mono(device.Device, 12, palette.SecondaryText);
            name.MaxWidth = 140 * Ui.Scale;
            item.Children.Add(name);
            legend.Children.Add(item);
        }
        return legend;
    }
}

/// <summary>A device's load over the last hour; gaps where no heartbeat came stay empty.</summary>
internal sealed class Sparkline : Canvas
{
    public Sparkline(IReadOnlyList<double?> points, Brush brush, double width = 64, double height = 18)
    {
        Width = width;
        Height = height;
        if (points.Count < 2) return;
        var step = width / (points.Count - 1);
        Polyline? line = null;
        for (var i = 0; i < points.Count; i++)
        {
            if (points[i] is not { } value)
            {
                line = null;
                continue;
            }
            var point = new Point(i * step, 1 + (height - 2) * (1 - Math.Clamp(value, 0, 100) / 100));
            if (line is null)
            {
                line = new Polyline { Stroke = brush, StrokeThickness = 1.5, StrokeLineJoin = PenLineJoin.Round };
                Children.Add(line);
            }
            line.Points.Add(point);
        }
        // A single reading has no line to draw; show it as a short dash.
        foreach (var single in Children.OfType<Polyline>().Where(l => l.Points.Count == 1).ToList())
            single.Points.Add(new Point(single.Points[0].X + 1.5, single.Points[0].Y));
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
            var label = Parts.Text(texts.SensorValue(unit, mark), 11, brush: palette.TertiaryText);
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
            var label = Parts.Text(texts.CurveTick(curves.Span, tick), 11, brush: palette.TertiaryText);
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

/// <summary>A day's jobs: one row per device, one bar per job, and a line for now.</summary>
internal sealed class TimelineChart : Grid
{
    private const double RowHeight = 22;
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
            name.MaxWidth = 96;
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
            foreach (var bar in row.Bars) AddBar(track, bar, row, width);
        }

        ticks.Children.Clear();
        overlay.Children.Clear();
        foreach (var tick in model.Ticks)
        {
            var label = Parts.Text(texts.TimeOfDay(tick), 11, brush: palette.TertiaryText);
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

    private void AddBar(Canvas track, TimelineBar bar, TimelineRow row, double width)
    {
        var failed = bar.Job.State.IsFailure();
        var color = failed ? palette.Failure : palette.Device(row.Color, row.Device);
        var left = X(bar.Start, width);
        var right = Math.Max(left + 3, X(bar.End, width));
        var block = new Border
        {
            Width = right - left,
            Height = 14,
            CornerRadius = new CornerRadius(3),
            Background = color,
        };
        Canvas.SetLeft(block, left);
        Canvas.SetTop(block, (RowHeight - 14) / 2);
        var tip = Texts.JobName(bar.Job) + "\n" + texts.TimeOfDay(bar.Start) + " – " +
            (bar.Job.State.IsActive() ? texts.StateName(bar.Job.State) : texts.TimeOfDay(bar.End)) + " · " + texts.StateName(bar.Job.State);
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
                Height = 14,
                RadiusX = 3,
                RadiusY = 3,
                Fill = color,
                Opacity = 0.3,
                Stroke = color,
                StrokeThickness = 1,
                StrokeDashArray = [2, 2],
            };
            Canvas.SetLeft(rest, start);
            Canvas.SetTop(rest, (RowHeight - 14) / 2);
            track.Children.Add(rest);
        }
    }
}

/// <summary>
/// The small logo: a laptop on four devices, in the accent colour with the screen filled by the
/// accent mixed into the background. Drawn from the same shapes as apps/design/logo/small-filled.svg.
/// </summary>
internal static class LogoMark
{
    public static Viewbox Create(Palette palette, double size)
    {
        var fg = palette.Accent;
        var screen = new SolidColorBrush(Palette.Mix(palette.AccentColor, ((SolidColorBrush)palette.Sidebar).Color, 0.35));
        var canvas = new Canvas { Width = 16, Height = 16 };
        void Add(double x, double y, double w, double h, double r, Brush fill)
        {
            var rect = new Rectangle { Width = w, Height = h, RadiusX = r, RadiusY = r, Fill = fill };
            Canvas.SetLeft(rect, x);
            Canvas.SetTop(rect, y);
            canvas.Children.Add(rect);
        }
        Add(6.75, 0, 2.5, 2.5, 0.6, fg);
        Add(13.5, 6.25, 2.5, 2.5, 0.6, fg);
        Add(6.75, 13.5, 2.5, 2.5, 0.6, fg);
        Add(0, 6.25, 2.5, 2.5, 0.6, fg);
        Add(3.5, 3.75, 9, 6.5, 1, fg);
        Add(4.75, 5, 6.5, 4, 0, screen);
        Add(2.75, 11, 10.5, 1.5, 0.75, fg);
        return new Viewbox { Width = size, Height = size, Child = canvas, VerticalAlignment = VerticalAlignment.Center };
    }
}
