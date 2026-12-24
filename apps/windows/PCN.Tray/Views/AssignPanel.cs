using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using PCN.Core.Design;
using PCN.Core.Display;
using PCN.Core.Models;

namespace PCN.Tray.Views;

/// <summary>The surface of the small panels that hang on a button.</summary>
internal static class PanelStyle
{
    public static Style For(Palette palette)
    {
        var style = new Style(typeof(FlyoutPresenter));
        style.Setters.Add(new Setter(Control.PaddingProperty, new Thickness(16)));
        style.Setters.Add(new Setter(Control.BackgroundProperty, palette.Background));
        style.Setters.Add(new Setter(Control.BorderBrushProperty, palette.Line));
        style.Setters.Add(new Setter(Control.CornerRadiusProperty, new CornerRadius(Tokens.Radius.Card)));
        style.Setters.Add(new Setter(FrameworkElement.MaxWidthProperty, 560.0));
        style.Setters.Add(new Setter(FrameworkElement.RequestedThemeProperty, palette.IsLight ? ElementTheme.Light : ElementTheme.Dark));
        return style;
    }
}

/// <summary>
/// Where a waiting job runs: left to the hub, or on a device a person picks. Each device says when
/// it would be done, and the button says what will happen.
/// </summary>
internal sealed class AssignPanel : StackPanel
{
    private readonly ViewContext ctx;
    private readonly Job job;
    private readonly AssignModel model;
    private readonly CheckBox first, force;
    private readonly TextBlock hint, refused;
    private readonly Button go;
    private AssignOption? chosen;

    /// <param name="place">Asks the hub; gives null, or why it refused.</param>
    public AssignPanel(ViewContext ctx, Job job, Action close, Func<Placement, Task<string?>> place)
    {
        (this.ctx, this.job) = (ctx, job);
        var (p, t) = (ctx.Palette, ctx.Texts);
        model = Assignment.Build(job, ctx.Model.State);
        chosen = model.Options.FirstOrDefault(o => o.Device == job.Placement?.Device);
        AccentResources.Put(Resources, p);
        Width = 360 * Ui.Scale;
        Spacing = 2;

        var title = Parts.Text(string.Format(t.Culture, t[TextKeys.AssignTitle], Texts.JobTitle(job)), 13, FontWeights.SemiBold, p.Text);
        title.Margin = new Thickness(0, 0, 0, 8);
        Children.Add(title);
        Children.Add(Choice(null, Parts.Text(t[TextKeys.AssignAutomatic], 13, brush: p.Text), t.AutomaticDetail(model)));
        foreach (var option in model.Options)
            Children.Add(Choice(option, Parts.Mono(option.Device, 13, p.Text), t.AssignDetail(option, ctx.Model.State, DateTimeOffset.Now)));

        var line = Parts.Hairline(p);
        line.Margin = new Thickness(0, 10, 0, 6);
        Children.Add(line);
        first = new CheckBox { Content = Parts.Text(t[TextKeys.AssignFirst], 13, brush: p.Text), IsChecked = job.Placement?.First == true };
        force = new CheckBox { Content = Parts.Text(t[TextKeys.AssignForce], 13, brush: p.Text), IsChecked = job.Placement?.Force == true };
        force.Checked += (_, _) => Update();
        force.Unchecked += (_, _) => Update();
        Children.Add(first);
        Children.Add(force);

        hint = Parts.Wrapping("", 12, p.SecondaryText);
        hint.Margin = new Thickness(0, 6, 0, 0);
        Children.Add(hint);
        refused = Parts.Wrapping("", 12, p.Failure);
        refused.Margin = new Thickness(0, 6, 0, 0);
        refused.Visibility = Visibility.Collapsed;
        Children.Add(refused);

        go = Parts.Button("", p, accent: true);
        go.Click += async (_, _) =>
        {
            go.IsEnabled = false;
            var problem = await place(new Placement { Device = chosen?.Device, Force = Forces, First = first.IsChecked == true });
            go.IsEnabled = true;
            if (problem is null)
            {
                close();
                return;
            }
            refused.Text = problem;
            refused.Visibility = Visibility.Visible;
        };
        var cancel = Parts.Button(t[TextKeys.Close], p, quiet: true);
        cancel.Click += (_, _) => close();
        var buttons = Parts.Stack(4, Orientation.Horizontal, cancel, go);
        buttons.HorizontalAlignment = HorizontalAlignment.Right;
        buttons.Margin = new Thickness(0, 14, 0, 0);
        Children.Add(buttons);
        Update();
        GotFocus += (_, _) =>
        {
            foreach (var choice in Children.OfType<RadioButton>()) choice.IsTabStop = true;
        };
    }

    private bool Forces => force.IsChecked == true && chosen is { CanForce: true };

    private RadioButton Choice(AssignOption? option, TextBlock name, string detail)
    {
        var words = Parts.Stack(1, Orientation.Vertical, name, Parts.Wrapping(detail, 12, ctx.Palette.SecondaryText));
        var choice = new RadioButton
        {
            Content = words,
            GroupName = "assign-" + job.Id,
            IsChecked = option == chosen,
            IsEnabled = option?.Kind != AssignKind.Impossible,
            // An opening panel puts the keyboard on its first stop, and a radio button that gets it that way
            // is chosen: at first only the one that is chosen already may have it.
            IsTabStop = option == chosen,
            MinHeight = 48 * Ui.Scale,
            Padding = new Thickness(8, 5, 0, 7),
            VerticalContentAlignment = VerticalAlignment.Center,
            HorizontalAlignment = HorizontalAlignment.Stretch,
        };
        if (!choice.IsEnabled) words.Opacity = 0.55;
        AutomationProperties.SetName(choice, name.Text + ", " + detail);
        choice.Checked += (_, _) =>
        {
            chosen = option;
            Update();
        };
        return choice;
    }

    /// <summary>The button and the hint follow the choice.</summary>
    private void Update()
    {
        if (go is null) return;
        refused.Visibility = Visibility.Collapsed;
        force.Visibility = chosen is { CanForce: true } ? Visibility.Visible : Visibility.Collapsed;
        var words = ctx.Texts.AssignButton(chosen, Forces);
        ((TextBlock)((StackPanel)go.Content).Children[0]).Text = words;
        AutomationProperties.SetName(go, words);
        // What the choice costs, then what to know about the run on that device.
        var notes = new[]
        {
            ctx.Texts.AssignHint(chosen, model.Best, Forces, ctx.Model.State, DateTimeOffset.Now),
            ctx.Texts.AssignForecast(job, chosen is null ? model.Best : chosen.Estimate),
        }.OfType<string>().ToList();
        hint.Text = string.Join("\n", notes);
        hint.Visibility = notes.Count == 0 ? Visibility.Collapsed : Visibility.Visible;
    }
}
