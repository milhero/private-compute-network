using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using PCN.Core.Display;
using PCN.Core.LocalApi;
using PCN.Core.Models;

namespace PCN.Tray.Views;

/// <summary>Until when a device keeps computing, whatever would pause it, and what comes after.</summary>
internal sealed class ExtendPanel : StackPanel
{
    private readonly ViewContext ctx;
    private readonly IReadOnlyList<ExtensionTime> offered;
    private readonly Segmented times;
    private readonly TimePicker clock;
    private readonly Button go;

    public ExtendPanel(ViewContext ctx, Device device, Action close)
    {
        this.ctx = ctx;
        var (p, t) = (ctx.Palette, ctx.Texts);
        var now = DateTimeOffset.Now;
        offered = ExtensionTimes.Suggested(now, ctx.Data.Zone);
        AccentResources.Put(Resources, p);
        Width = 390 * Ui.Scale; // the four times in one line, also in English
        Spacing = 12;
        Children.Add(Parts.Text(string.Format(t.Culture, t[TextKeys.ExtendTitle], device.Name), 13, FontWeights.SemiBold, p.Text));

        times = new Segmented(p, t[TextKeys.ExtendUntil], [.. offered.Select(t.ExtensionTimeName), t[TextKeys.ExtendOther]]) { HorizontalAlignment = HorizontalAlignment.Left };
        // To change an exception, begin with the one there is.
        var current = device.ExtensionAt(now)?.Until;
        if (current is not null)
        {
            var same = offered.ToList().FindIndex(o => o.Until == current);
            times.Select(same < 0 ? offered.Count : same, raise: false);
        }
        times.SelectionChanged += (_, _) => Update();
        Children.Add(times);
        clock = new TimePicker
        {
            ClockIdentifier = t.Culture.DateTimeFormat.ShortTimePattern.Contains('H') ? "24HourClock" : "12HourClock",
            MinuteIncrement = 5,
            Time = current is { } end ? TimeZoneInfo.ConvertTime(end, ctx.Data.Zone).TimeOfDay : TimeSpan.FromHours(2),
            HorizontalAlignment = HorizontalAlignment.Stretch,
        };
        AutomationProperties.SetName(clock, t[TextKeys.ExtendUntil]);
        clock.TimeChanged += (_, _) => Update();
        Children.Add(clock);
        Children.Add(Parts.Wrapping(t.ExtendEffect(device, now), 12, p.SecondaryText));
        var refused = Parts.Wrapping("", 12, p.Failure);
        refused.Visibility = Visibility.Collapsed;
        Children.Add(refused);

        go = Parts.Button("", p, accent: true);
        go.Click += async (_, _) =>
        {
            go.IsEnabled = false;
            try
            {
                await ctx.Data.Api.ExtendAsync(device.Name, Until);
                await ctx.Model.RefreshAsync();
                close();
            }
            catch (BackendException e)
            {
                refused.Text = string.Format(t.Culture, t[TextKeys.ExtendFailed], t.LoadProblem(e));
                refused.Visibility = Visibility.Visible;
            }
            go.IsEnabled = true;
        };
        var cancel = Parts.Button(t[TextKeys.Close], p, quiet: true);
        cancel.Click += (_, _) => close();
        var buttons = Parts.Stack(4, Orientation.Horizontal, cancel, go);
        buttons.HorizontalAlignment = HorizontalAlignment.Right;
        Children.Add(buttons);
        Update();
    }

    private DateTimeOffset Until => times.Selected < offered.Count
        ? offered[times.Selected].Until
        : ExtensionTimes.Next(clock.Time, DateTimeOffset.Now, ctx.Data.Zone);

    private void Update()
    {
        clock.Visibility = times.Selected < offered.Count ? Visibility.Collapsed : Visibility.Visible;
        var words = string.Format(ctx.Texts.Culture, ctx.Texts[TextKeys.ExtendConfirm], ctx.Texts.TimeOfDay(Until));
        ((TextBlock)((StackPanel)go.Content).Children[0]).Text = words;
        AutomationProperties.SetName(go, words);
    }
}
