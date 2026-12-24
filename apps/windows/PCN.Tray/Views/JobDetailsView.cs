using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using PCN.Core.Display;
using PCN.Core.Models;
using PCN.Core.State;

namespace PCN.Tray.Views;

/// <summary>
/// The "Details" toggle above a log and, once opened, what the job uses and how long it would
/// take on each device. Closed it is one small button; with nothing to show it is not there at all.
/// </summary>
internal sealed class JobDetailsView : StackPanel
{
    /// <summary>Opened details stay open when the log is shown again.</summary>
    private static readonly HashSet<string> Opened = [];

    private readonly ViewContext ctx;
    private readonly StackPanel body = new() { Spacing = 4, Margin = new Thickness(0, 2, 0, 4) };
    private readonly FontIcon arrow;
    private readonly Button toggle;
    private JobDetails? details;
    private string id = "";

    public JobDetailsView(ViewContext ctx)
    {
        this.ctx = ctx;
        var p = ctx.Palette;
        arrow = Parts.Glyph(Glyphs.Down, 9, p.SecondaryText);
        var label = Parts.Stack(5, Orientation.Horizontal, Parts.Text(ctx.Texts[TextKeys.Details], 12, brush: p.SecondaryText), arrow);
        toggle = Parts.RowButton(label, ctx.Texts[TextKeys.Details], p, new Thickness(6, 2, 6, 3));
        toggle.HorizontalAlignment = HorizontalAlignment.Left;
        toggle.Margin = new Thickness(-6, 0, 0, 0);
        toggle.Click += (_, _) =>
        {
            if (!Opened.Remove(id)) Opened.Add(id);
            Draw();
        };
        Children.Add(toggle);
        Children.Add(body);
        Visibility = Visibility.Collapsed;
    }

    /// <summary>Shows a job as it is now; draws again only when a figure changed.</summary>
    public void Show(Job job, NetworkState state)
    {
        var device = state.Devices.FirstOrDefault(d => d.Name == job.Device);
        var next = ctx.Texts.Details(job, device);
        if (id == job.Id && Same(details, next)) return;
        (id, details) = (job.Id, next);
        Draw();
    }

    private static bool Same(JobDetails? a, JobDetails? b) =>
        a is null ? b is null : b is not null && a.Usage == b.Usage && a.Needs == b.Needs && a.Comparison.SequenceEqual(b.Comparison);

    private void Draw()
    {
        body.Children.Clear();
        Visibility = details is null ? Visibility.Collapsed : Visibility.Visible;
        var open = Opened.Contains(id);
        arrow.Glyph = open ? Glyphs.Up : Glyphs.Down;
        body.Visibility = open ? Visibility.Visible : Visibility.Collapsed;
        AutomationProperties.SetItemStatus(toggle, open ? "expanded" : "collapsed");
        if (details is null || !open) return;

        var (p, t) = (ctx.Palette, ctx.Texts);
        void Caption(string key)
        {
            var caption = Parts.Caption(t[key], p);
            if (body.Children.Count > 0) caption.Margin = new Thickness(0, 6, 0, 0);
            body.Children.Add(caption);
        }
        foreach (var (key, text) in new[] { (TextKeys.DetailsUsage, details.Usage), (TextKeys.DetailsNeeds, details.Needs) })
        {
            if (text is null) continue;
            Caption(key);
            body.Children.Add(Parts.Text(text, 13, brush: p.Text));
        }
        if (details.Comparison.Count == 0) return;
        Caption(TextKeys.DetailsCompared);
        // One grid for all lines, so the times start at the same place.
        var lines = Parts.Columns(Parts.Auto, Parts.Auto, Parts.Star);
        lines.ColumnSpacing = 14;
        lines.RowSpacing = 3;
        for (var i = 0; i < details.Comparison.Count; i++)
        {
            var line = details.Comparison[i];
            lines.RowDefinitions.Add(new RowDefinition { Height = Parts.Auto });
            var device = Parts.Mono(line.Device, 12, line.Own ? p.Text : p.SecondaryText, line.Own ? FontWeights.SemiBold : null);
            device.MaxWidth = 160 * Ui.Scale;
            lines.Children.Add(device.At(0, i));
            lines.Children.Add(Parts.Text(line.Time, 12, brush: line.Own ? p.Text : p.SecondaryText).At(1, i));
            if (line.Note is { } note) lines.Children.Add((line.Own ? Parts.Wrapping(note, 12, p.SecondaryText) : Parts.Text(note, 12, brush: p.SecondaryText)).At(2, i));
        }
        body.Children.Add(lines);
    }
}
