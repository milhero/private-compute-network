using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Controls.Primitives;
using Microsoft.UI.Xaml.Input;
using PCN.Core.Display;

namespace PCN.Tray.Views;

/// <summary>
/// The pieces of the settings page: groups of rows in a card, a row with a label, a line of
/// detail and a control on the right, and a place below for the message when a change is refused.
/// </summary>
internal sealed class SettingRows(Palette p)
{
    /// <summary>A titled card of rows, separated by hairlines. Null rows are left out.</summary>
    public StackPanel Group(string? title, params FrameworkElement?[] rows)
    {
        var card = new StackPanel();
        var first = true;
        foreach (var row in rows)
        {
            if (row is null) continue;
            if (!first) card.Children.Add(Parts.Hairline(p));
            card.Children.Add(row);
            first = false;
        }
        var group = new StackPanel { Spacing = 8 };
        if (title is not null)
        {
            var caption = Parts.Caption(title, p);
            caption.Margin = new Thickness(4, 0, 0, 0);
            group.Children.Add(caption);
        }
        group.Children.Add(Parts.Card(p, card, new Thickness(18, 4, 18, 4)));
        return group;
    }

    /// <summary>A note under a group, e.g. that device colours apply everywhere.</summary>
    public TextBlock Note(string text)
    {
        var note = Parts.Wrapping(text, 12, p.TertiaryText);
        note.Margin = new Thickness(4, -2, 0, 0);
        return note;
    }

    public Row Row(string label, string? detail = null, FrameworkElement? control = null) => new(p, label, detail, control);

    public ComboBox Choice(string name, IReadOnlyList<string> items, int selected, Action<int> changed)
    {
        var box = new ComboBox { MinWidth = 220, VerticalAlignment = VerticalAlignment.Center };
        foreach (var item in items) box.Items.Add(item);
        box.SelectedIndex = Math.Clamp(selected, 0, Math.Max(0, items.Count - 1));
        AutomationProperties.SetName(box, name);
        box.SelectionChanged += (_, _) =>
        {
            if (box.SelectedIndex >= 0) changed(box.SelectedIndex);
        };
        return box;
    }

    public ToggleSwitch Toggle(string name, bool on, Action<bool> changed)
    {
        var toggle = Parts.Switch(name);
        toggle.IsOn = on;
        toggle.Toggled += (_, _) => changed(toggle.IsOn);
        return toggle;
    }

    /// <summary>
    /// A slider of whole steps that reports a value only when it is let go (pointer released or
    /// a key lifted), so dragging does not send every step to the agent.
    /// </summary>
    public Slider Slider(string name, int min, int max, int value, Action<int> moved, Action<int> released)
    {
        var slider = new Slider
        {
            Minimum = min,
            Maximum = max,
            Value = value,
            StepFrequency = 1,
            SmallChange = 1,
            LargeChange = Math.Max(1, (max - min) / 8),
            Width = 240 * Ui.Scale,
            VerticalAlignment = VerticalAlignment.Center,
            IsThumbToolTipEnabled = false,
        };
        AutomationProperties.SetName(slider, name);
        var sent = value;
        void Release()
        {
            var now = (int)Math.Round(slider.Value);
            if (now == sent) return;
            sent = now;
            released(now);
        }
        slider.ValueChanged += (_, e) => moved((int)Math.Round(e.NewValue));
        slider.AddHandler(UIElement.PointerReleasedEvent, new PointerEventHandler((_, _) => Release()), handledEventsToo: true);
        slider.PointerCaptureLost += (_, _) => Release();
        slider.KeyUp += (_, _) => Release();
        slider.LostFocus += (_, _) => Release();
        // Put back without reporting, after a refusal.
        slider.Tag = new Action<int>(v =>
        {
            sent = v;
            slider.Value = v;
        });
        return slider;
    }

    /// <summary>Moves a slider made by <see cref="Slider"/> without reporting it.</summary>
    public static void Reset(Slider slider, int value) => (slider.Tag as Action<int>)?.Invoke(value);
}

/// <summary>A settings row: label and detail on the left, the control on the right, a message below.</summary>
internal sealed class Row : Grid
{
    private readonly Palette p;
    private readonly TextBlock problem;

    public Row(Palette palette, string label, string? detail, FrameworkElement? control)
    {
        p = palette;
        ColumnDefinitions.Add(new ColumnDefinition { Width = Parts.Star });
        ColumnDefinitions.Add(new ColumnDefinition { Width = Parts.Auto });
        RowDefinitions.Add(new RowDefinition { Height = Parts.Auto });
        RowDefinitions.Add(new RowDefinition { Height = Parts.Auto });
        ColumnSpacing = 24;
        Padding = new Thickness(0, 12, 0, 12);
        MinHeight = 52;

        var text = new StackPanel { Spacing = 2, VerticalAlignment = VerticalAlignment.Center };
        Label = Parts.Text(label, 14, brush: p.Text);
        Label.TextWrapping = TextWrapping.Wrap;
        Label.MaxLines = 2;
        text.Children.Add(Label);
        Detail = Parts.Wrapping(detail ?? "", 12.5, p.SecondaryText);
        Detail.Visibility = string.IsNullOrEmpty(detail) ? Visibility.Collapsed : Visibility.Visible;
        text.Children.Add(Detail);
        Children.Add(text);
        if (control is not null) Children.Add(control.At(1));

        problem = Parts.Wrapping("", 12.5, p.Failure).At(0, 1);
        Grid.SetColumnSpan(problem, 2);
        problem.Margin = new Thickness(0, 6, 0, 0);
        problem.Visibility = Visibility.Collapsed;
        Children.Add(problem);
    }

    public TextBlock Label { get; }
    public TextBlock Detail { get; }

    public void SetDetail(string? text)
    {
        Detail.Text = text ?? "";
        Detail.Visibility = string.IsNullOrEmpty(text) ? Visibility.Collapsed : Visibility.Visible;
    }

    /// <summary>Shows why a change was refused; null hides it.</summary>
    public void Problem(string? message)
    {
        problem.Foreground = p.Failure;
        problem.Text = message ?? "";
        problem.Visibility = message is null ? Visibility.Collapsed : Visibility.Visible;
    }

    /// <summary>A quiet note in place of the problem, e.g. "2.1 GB freed".</summary>
    public void Note(string message)
    {
        Problem(message);
        problem.Foreground = p.SecondaryText;
    }
}
