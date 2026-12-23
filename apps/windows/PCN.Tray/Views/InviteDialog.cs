using System.Runtime.InteropServices;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using PCN.Core.Display;
using PCN.Core.Models;
using PCN.Core.State;
using Windows.ApplicationModel.DataTransfer;

namespace PCN.Tray.Views;

/// <summary>Leads through letting one device in: its purpose, the command for it, the number it shows.</summary>
internal sealed class InviteDialog
{
    private static readonly (DevicePurpose Purpose, string Label, string Detail)[] Purposes =
    [
        (DevicePurpose.Both, TextKeys.InviteBoth, TextKeys.InviteBothDetail),
        (DevicePurpose.Run, TextKeys.InviteRun, TextKeys.InviteRunDetail),
        (DevicePurpose.RunApp, TextKeys.InviteRunApp, TextKeys.InviteRunAppDetail),
        (DevicePurpose.Send, TextKeys.InviteSend, TextKeys.InviteSendDetail),
        (DevicePurpose.HomeAssistant, TextKeys.InviteHomeAssistant, TextKeys.InviteHomeAssistantDetail),
    ];

    private readonly Palette p;
    private readonly Texts t;
    private readonly DeviceInvitation invitation;
    private readonly ContentDialog dialog;
    private readonly StackPanel step = new() { Spacing = 14 };
    private readonly TextBlock problem;
    private readonly TextBox number = new()
    {
        PlaceholderText = "000 000",
        FontFamily = Ui.Mono,
        FontSize = 20 * Ui.Scale,
        Width = 160 * Ui.Scale,
        HorizontalAlignment = HorizontalAlignment.Left,
    };
    private InviteStep? shown;
    private bool open;

    private InviteDialog(ViewContext ctx, XamlRoot root)
    {
        (p, t) = (ctx.Palette, ctx.Texts);
        invitation = new DeviceInvitation(ctx.Data.Api, ctx.Model.State.ThisDevice?.Hub);
        problem = Parts.Wrapping("", 13, p.Failure);
        dialog = new ContentDialog
        {
            XamlRoot = root,
            RequestedTheme = p.IsLight ? ElementTheme.Light : ElementTheme.Dark,
            Title = t[TextKeys.AddDevice],
            Content = Parts.Stack(14, Orientation.Vertical, step, problem),
            DefaultButton = ContentDialogButton.Primary,
        };
        dialog.PrimaryButtonClick += (_, e) =>
        {
            // The dialog stays for the next step; only its other button closes it.
            e.Cancel = true;
            if (invitation.Step == InviteStep.Number) Confirm();
            else Start();
        };
        dialog.Closing += (_, e) => e.Cancel = invitation.Busy;
        number.TextChanged += (_, _) => Update();
        number.Loaded += (_, _) => number.Focus(FocusState.Programmatic);
    }

    /// <summary>Shows the dialog until it is closed; an invitation still open then is withdrawn.</summary>
    public static async Task ShowAsync(ViewContext ctx, XamlRoot root)
    {
        var view = new InviteDialog(ctx, root);
        view.Update();
        view.invitation.Changed += view.Update;
        view.open = true;
        _ = view.Look();
        try
        {
            await view.dialog.ShowAsync();
        }
        finally
        {
            view.open = false;
            view.invitation.Changed -= view.Update;
            await view.invitation.CloseAsync();
        }
    }

    private async Task Look()
    {
        while (open)
        {
            await Task.Delay(1000);
            if (open) await invitation.LookAsync();
        }
    }

    private void Start() => _ = invitation.StartAsync();

    private void Confirm()
    {
        var typed = number.Text;
        number.Text = "";
        _ = invitation.ConfirmAsync(typed);
    }

    /// <summary>The controls of a step stay while it lasts, so nothing is replaced under the keyboard.</summary>
    private void Update()
    {
        if (shown != invitation.Step)
        {
            shown = invitation.Step;
            step.Children.Clear();
            foreach (var part in Content()) step.Children.Add(part);
            (dialog.PrimaryButtonText, dialog.CloseButtonText) = invitation.Step switch
            {
                InviteStep.Purpose => (t[TextKeys.InviteNext], t[TextKeys.Cancel]),
                InviteStep.Number => (t[TextKeys.InviteLetIn], t[TextKeys.Cancel]),
                InviteStep.Code => ("", t[TextKeys.Cancel]),
                InviteStep.Done => ("", t[TextKeys.LogClose]),
                _ => (t[TextKeys.InviteAgain], t[TextKeys.Cancel]),
            };
        }
        dialog.IsPrimaryButtonEnabled = !invitation.Busy &&
            (invitation.Step != InviteStep.Number || DeviceInvitation.Number(number.Text) is not null);
        problem.Text = invitation switch
        {
            { Problem: { } error } => t.LoadProblem(error),
            { Wrong: true, Step: InviteStep.Number, Invitation: { } waiting } => Format(TextKeys.InviteWrong, waiting.Device, waiting.TriesLeft),
            _ => "",
        };
        problem.Visibility = problem.Text.Length == 0 ? Visibility.Collapsed : Visibility.Visible;
    }

    private IEnumerable<UIElement> Content()
    {
        switch (invitation.Step)
        {
            case InviteStep.Purpose:
                return Purpose();
            case InviteStep.Code:
                return Code();
            case InviteStep.Number when invitation.Invitation is { } waiting:
                var question = Format(TextKeys.InviteNumber, waiting.Device, waiting.System);
                AutomationProperties.SetName(number, question);
                List<UIElement> parts = [Parts.Wrapping(question, 14, p.Text), number];
                if (waiting.Replaces) parts.Add(Parts.Wrapping(Format(TextKeys.InviteReplaces, waiting.Device), 12.5, p.SecondaryText));
                return parts;
            case InviteStep.Done:
                return [Parts.Wrapping(Format(TextKeys.InviteDone, invitation.Invitation?.Device ?? ""), 14, p.Text)];
            case InviteStep.Refused:
                return [Parts.Wrapping(t[TextKeys.InviteRefused], 14, p.Text)];
            default:
                return [Parts.Wrapping(t[TextKeys.InviteExpired], 14, p.Text)];
        }
    }

    private IEnumerable<UIElement> Purpose()
    {
        var detail = Parts.Wrapping("", 12.5, p.SecondaryText);
        var managing = new CheckBox { Content = Parts.Text(t[TextKeys.InviteAdmin], 14, brush: p.Text), IsChecked = invitation.Managing };
        managing.Click += (_, _) => invitation.Managing = managing.IsChecked == true;
        var choices = new RadioButtons { Header = Parts.Text(t[TextKeys.InvitePurpose], 14, brush: p.Text) };
        foreach (var (_, label, _) in Purposes) choices.Items.Add(t[label]);
        choices.SelectionChanged += (_, _) =>
        {
            if (choices.SelectedIndex < 0) return;
            var chosen = Purposes[choices.SelectedIndex];
            invitation.Purpose = chosen.Purpose;
            detail.Text = t[chosen.Detail];
            managing.Visibility = chosen.Purpose.MayManage() ? Visibility.Visible : Visibility.Collapsed;
        };
        choices.SelectedIndex = Array.FindIndex(Purposes, c => c.Purpose == invitation.Purpose);
        return [choices, detail, managing];
    }

    private IEnumerable<UIElement> Code()
    {
        var command = invitation.Command ?? "";
        var text = Parts.Mono(command, 13, p.Text);
        text.TextWrapping = TextWrapping.Wrap;
        text.MaxLines = 0;
        text.IsTextSelectionEnabled = true;
        var copy = new Button { Content = t[TextKeys.Copy], VerticalAlignment = VerticalAlignment.Center };
        copy.Click += (_, _) =>
        {
            var package = new DataPackage();
            package.SetText(command);
            try
            {
                Clipboard.SetContent(package);
                copy.Content = t[TextKeys.Copied];
            }
            catch (COMException)
            {
                // Another program holds the clipboard; the button still says "Copy".
            }
        };
        var line = Parts.Columns(Parts.Star, Parts.Auto);
        line.ColumnSpacing = 12;
        line.Children.Add(text);
        line.Children.Add(copy.At(1));
        var home = invitation.Purpose == DevicePurpose.HomeAssistant;
        List<UIElement> parts =
        [
            Parts.Wrapping(t[home ? TextKeys.InviteHomeAssistantCode : TextKeys.InviteCommand], 14, p.Text),
            Parts.Card(p, line, new Thickness(14, 10, 10, 10)),
        ];
        if (home && invitation.Address is { } address)
        {
            var where = Parts.Wrapping(Format(TextKeys.InviteHubAddress, address), 14, p.Text);
            where.IsTextSelectionEnabled = true;
            parts.Add(where);
        }
        var until = invitation.Invitation?.Expires is { } expires ? t.TimeOfDay(expires) : "–";
        parts.Add(Parts.Stack(10, Orientation.Horizontal,
            new ProgressRing { IsActive = true, Width = 16, Height = 16 },
            Parts.Text(Format(TextKeys.InviteWaiting, until), 13, brush: p.SecondaryText)));
        return parts;
    }

    private string Format(string key, params object[] args) => string.Format(t.Culture, t[key], args);
}
