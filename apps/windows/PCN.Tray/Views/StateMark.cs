using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Automation.Peers;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using Microsoft.UI.Xaml.Shapes;
using PCN.Core.Display;
using Windows.Foundation;

namespace PCN.Tray.Views;

/// <summary>The sign of a device or a job, 10 px in size: each state has its own shape and colour.</summary>
internal sealed class StateMark : Canvas
{
    public const double Size = 10;

    private readonly Palette palette;
    private Mark? shown;

    public StateMark(Palette palette, Mark mark)
    {
        this.palette = palette;
        Width = Height = Size;
        VerticalAlignment = VerticalAlignment.Center;
        // The words beside it say the same; a screen reader skips the drawing.
        AutomationProperties.SetAccessibilityView(this, AccessibilityView.Raw);
        Show(mark);
    }

    public void Show(Mark mark)
    {
        if (mark == shown) return;
        shown = mark;
        Children.Clear();
        var brush = palette.For(mark);
        switch (mark)
        {
            case Mark.Computing:
                Add(new Ellipse { Width = 8, Height = 8, Fill = brush }, 1, 1);
                break;
            case Mark.Failed:
                Stroke(brush, 2, new Point(1.5, 1.5), new Point(8.5, 8.5));
                Stroke(brush, 2, new Point(8.5, 1.5), new Point(1.5, 8.5));
                break;
            case Mark.Special:
                Children.Add(new Polygon { Fill = brush, Points = { new Point(5, 0), new Point(10, 5), new Point(5, 10), new Point(0, 5) } });
                break;
            case Mark.Done:
                Stroke(brush, 1.8, new Point(1, 5.5), new Point(3.8, 8.3), new Point(9, 2));
                break;
            case Mark.Paused:
                Add(new Rectangle { Width = 2.5, Height = 9, Fill = brush }, 1.5, 0.5);
                Add(new Rectangle { Width = 2.5, Height = 9, Fill = brush }, 6, 0.5);
                break;
            default:
                Add(new Ellipse { Width = 8, Height = 8, Stroke = brush, StrokeThickness = 1.5 }, 1, 1);
                break;
        }
    }

    private void Add(UIElement shape, double x, double y)
    {
        SetLeft(shape, x);
        SetTop(shape, y);
        Children.Add(shape);
    }

    private void Stroke(Brush brush, double thickness, params Point[] points)
    {
        var line = new Polyline
        {
            Stroke = brush,
            StrokeThickness = thickness,
            StrokeStartLineCap = PenLineCap.Round,
            StrokeEndLineCap = PenLineCap.Round,
            StrokeLineJoin = PenLineJoin.Round,
        };
        foreach (var point in points) line.Points.Add(point);
        Children.Add(line);
    }
}
