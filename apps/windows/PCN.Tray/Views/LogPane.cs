using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Input;
using PCN.Core.Display;
using PCN.Core.LocalApi;
using PCN.Core.Models;

namespace PCN.Tray.Views;

/// <summary>
/// A job's log beside a list. A running job's log is followed as it is written; a finished one is
/// read once. Only the last part of a very long log is kept on screen.
/// </summary>
internal sealed class LogPane : Grid
{
    private const int MaxChars = 200_000;

    private readonly ViewContext ctx;
    private readonly TextBlock title;
    private readonly Border live;
    private readonly TextBlock body;
    private readonly ScrollViewer scroller;
    private readonly LogBuffer buffer = new(MaxChars);
    private readonly Microsoft.UI.Dispatching.DispatcherQueueTimer flush;
    private readonly JobDetailsView details;
    private readonly FlatButton copy;
    private readonly FontIcon copyIcon;
    private readonly Microsoft.UI.Dispatching.DispatcherQueueTimer copied;
    private CancellationTokenSource? following;

    public LogPane(ViewContext ctx)
    {
        this.ctx = ctx;
        var p = ctx.Palette;
        Width = Ui.LogWidth;
        Background = p.Sidebar;
        BorderBrush = p.Line;
        BorderThickness = new Thickness(1, 0, 0, 0);
        RowDefinitions.Add(new RowDefinition { Height = Parts.Auto });
        RowDefinitions.Add(new RowDefinition { Height = Parts.Auto });
        RowDefinitions.Add(new RowDefinition { Height = Parts.Star });
        Visibility = Visibility.Collapsed;

        var header = Parts.Columns(Parts.Star, Parts.Auto, Parts.Auto, Parts.Auto);
        header.ColumnSpacing = 8;
        header.Padding = new Thickness(16, 14, 10, 10);
        title = Parts.Text("", 13, FontWeights.SemiBold, p.Text);
        header.Children.Add(title);
        live = new Border
        {
            CornerRadius = new CornerRadius(8),
            Background = p.Accent,
            Padding = new Thickness(7, 1, 7, 2),
            VerticalAlignment = VerticalAlignment.Center,
            Child = Parts.Text(ctx.Texts[TextKeys.LogLive], 11, FontWeights.SemiBold, p.OnAccent),
            Visibility = Visibility.Collapsed,
        }.At(1);
        header.Children.Add(live);
        copyIcon = Parts.Glyph(Glyphs.Copy, 13, p.SecondaryText);
        copy = Parts.RowButton(copyIcon, ctx.Texts[TextKeys.LogCopy], p, new Thickness(9, 0, 9, 0)).At(2);
        copy.Height = 32 * Ui.Scale;
        copy.Click += (_, _) => Copy();
        header.Children.Add(copy);
        ShowCopied(false);
        copied = ctx.Dispatcher.CreateTimer();
        copied.Interval = TimeSpan.FromSeconds(2);
        copied.IsRepeating = false;
        copied.Tick += (_, _) => ShowCopied(false);
        var close = Parts.Button(ctx.Texts[TextKeys.LogClose], p, glyph: Glyphs.Close, quiet: true).At(3);
        close.Click += (_, _) => Hide();
        var escape = new KeyboardAccelerator { Key = Windows.System.VirtualKey.Escape };
        escape.Invoked += (_, e) =>
        {
            if (Visibility != Visibility.Visible) return;
            e.Handled = true;
            Hide();
        };
        KeyboardAccelerators.Add(escape);
        KeyboardAcceleratorPlacementMode = KeyboardAcceleratorPlacementMode.Hidden;
        header.Children.Add(close);
        Children.Add(header);
        // A finished job has no card any more; its comparison shows here, above the log.
        details = new JobDetailsView(ctx) { Margin = new Thickness(16, 0, 16, 10) }.At(0, 1);
        Children.Add(details);

        body = Parts.Mono("", 12, p.Text);
        body.MaxLines = 0;
        body.TextTrimming = TextTrimming.None;
        body.IsTextSelectionEnabled = true;
        body.VerticalAlignment = VerticalAlignment.Top;
        scroller = new ScrollViewer
        {
            Content = body,
            Padding = new Thickness(16, 0, 16, 16),
            HorizontalScrollBarVisibility = ScrollBarVisibility.Auto,
            VerticalScrollBarVisibility = ScrollBarVisibility.Auto,
        }.At(0, 2);
        Children.Add(scroller);

        // Pieces are collected and drawn a few times a second: a long log arrives in thousands of
        // pieces, and drawing each would hold up the window.
        flush = ctx.Dispatcher.CreateTimer();
        flush.Interval = TimeSpan.FromMilliseconds(150);
        flush.Tick += (_, _) => Draw();
    }

    public string? JobId { get; private set; }

    /// <summary>
    /// Shows a job's log. It is read as a stream in both cases: a running job's log goes on until
    /// the job ends, a finished one ends at once. Reading it as a stream keeps a very large log
    /// from having to fit into one answer; only its end is kept.
    /// </summary>
    public async void Show(Job job)
    {
        Stop();
        JobId = job.Id;
        Visibility = Visibility.Visible;
        title.Text = string.Format(ctx.Texts.Culture, ctx.Texts[TextKeys.LogTitle], Texts.JobTitle(job));
        details.Show(job, ctx.Model.State);
        body.Text = "";
        body.Foreground = ctx.Palette.Text;
        buffer.Clear();
        var cancel = following = new CancellationTokenSource();
        var token = cancel.Token;
        try
        {
            live.Visibility = job.State.IsActive() || job.State == JobState.Queued ? Visibility.Visible : Visibility.Collapsed;
            flush.Start();
            await foreach (var piece in ctx.Data.Api.FollowLogAsync(job.Id, 0, token))
            {
                if (token.IsCancellationRequested) return;
                buffer.Append(piece);
            }
            if (token.IsCancellationRequested) return;
            flush.Stop();
            Draw();
            live.Visibility = Visibility.Collapsed;
            if (buffer.IsEmpty) Note(ctx.Texts[TextKeys.LogEmpty]);
        }
        catch (OperationCanceledException)
        {
        }
        catch (Exception e) when (e is BackendException or HttpRequestException or IOException)
        {
            if (!token.IsCancellationRequested) Note(string.Format(ctx.Texts.Culture, ctx.Texts[TextKeys.LoadFailed], ctx.Texts.LoadProblem(e)));
        }
        catch (Exception e)
        {
            Services.CrashLog.Write("log", e);
            if (!token.IsCancellationRequested) Note(string.Format(ctx.Texts.Culture, ctx.Texts[TextKeys.LoadFailed], ctx.Texts.LoadProblem(e)));
        }
    }

    /// <summary>The part of the log on screen, for a ticket or a coding agent.</summary>
    private void Copy()
    {
        if (body.Text.Length == 0) return;
        var package = new Windows.ApplicationModel.DataTransfer.DataPackage();
        package.SetText(body.Text);
        Windows.ApplicationModel.DataTransfer.Clipboard.SetContent(package);
        // Kept after the app quits.
        Windows.ApplicationModel.DataTransfer.Clipboard.Flush();
        ShowCopied(true);
        copied.Start();
    }

    private void ShowCopied(bool done)
    {
        copyIcon.Glyph = done ? Glyphs.Check : Glyphs.Copy;
        ToolTipService.SetToolTip(copy, ctx.Texts[done ? TextKeys.LogCopied : TextKeys.LogCopy]);
    }

    private void Note(string text)
    {
        flush.Stop();
        live.Visibility = Visibility.Collapsed;
        body.Foreground = ctx.Palette.SecondaryText;
        body.Text = text;
    }

    /// <summary>Draws what arrived since the last time; stays at the end if the reader was there.</summary>
    private void Draw()
    {
        if (buffer.Take() is not { } text) return;
        var atEnd = scroller.VerticalOffset >= scroller.ScrollableHeight - 24;
        body.Text = text;
        if (atEnd)
        {
            scroller.UpdateLayout();
            scroller.ChangeView(null, scroller.ScrollableHeight, null, disableAnimation: true);
        }
    }

    public void Hide()
    {
        Stop();
        JobId = null;
        Visibility = Visibility.Collapsed;
    }

    public void Stop()
    {
        flush.Stop();
        following?.Cancel();
        following?.Dispose();
        following = null;
        live.Visibility = Visibility.Collapsed;
    }
}
