using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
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
        RowDefinitions.Add(new RowDefinition { Height = Parts.Star });
        Visibility = Visibility.Collapsed;

        var header = Parts.Columns(Parts.Star, Parts.Auto, Parts.Auto);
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
        var close = Parts.Button(ctx.Texts[TextKeys.LogClose], p, glyph: Glyphs.Close, quiet: true).At(2);
        close.Click += (_, _) => Hide();
        header.Children.Add(close);
        Children.Add(header);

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
        }.At(0, 1);
        Children.Add(scroller);
    }

    public string? JobId { get; private set; }

    public async void Show(Job job)
    {
        Stop();
        JobId = job.Id;
        Visibility = Visibility.Visible;
        title.Text = string.Format(ctx.Texts.Culture, ctx.Texts[TextKeys.LogTitle], Texts.JobTitle(job));
        body.Text = "";
        body.Foreground = ctx.Palette.Text;
        var cancel = following = new CancellationTokenSource();
        var token = cancel.Token;
        try
        {
            if (job.State.IsActive() || job.State == JobState.Queued)
            {
                live.Visibility = Visibility.Visible;
                await foreach (var piece in ctx.Data.Api.FollowLogAsync(job.Id, 0, token))
                {
                    if (token.IsCancellationRequested) return;
                    Append(piece);
                }
                if (!token.IsCancellationRequested) live.Visibility = Visibility.Collapsed;
            }
            else
            {
                var chunk = await ctx.Data.Api.GetLogAsync(job.Id, 0, token);
                if (token.IsCancellationRequested) return;
                Append(chunk.Text);
            }
            if (body.Text.Length == 0) Note(ctx.Texts[TextKeys.LogEmpty]);
        }
        catch (OperationCanceledException)
        {
        }
        catch (BackendException e)
        {
            if (!token.IsCancellationRequested) Note(string.Format(ctx.Texts.Culture, ctx.Texts[TextKeys.LoadFailed], ctx.Texts.LoadProblem(e)));
        }
    }

    private void Note(string text)
    {
        live.Visibility = Visibility.Collapsed;
        body.Foreground = ctx.Palette.TertiaryText;
        body.Text = text;
    }

    private void Append(string piece)
    {
        var atEnd = scroller.VerticalOffset >= scroller.ScrollableHeight - 24;
        var text = body.Text + piece;
        if (text.Length > MaxChars)
        {
            // Keep whole lines: cut at the first line break after the limit.
            var cut = text.IndexOf('\n', text.Length - MaxChars);
            text = cut >= 0 ? text[(cut + 1)..] : text[^MaxChars..];
        }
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
        following?.Cancel();
        following?.Dispose();
        following = null;
        live.Visibility = Visibility.Collapsed;
    }
}
