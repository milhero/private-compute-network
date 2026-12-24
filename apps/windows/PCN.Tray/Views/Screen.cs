using Microsoft.UI.Dispatching;
using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using PCN.Core.Display;
using PCN.Core.LocalApi;
using PCN.Core.Models;
using PCN.Core.State;
using PCN.Tray.Services;

namespace PCN.Tray.Views;

public enum PageKind
{
    Now,
    History,
    Statistics,
    Settings,
    /// <summary>One device; opened with <see cref="IAppActions.ShowDevice"/>.</summary>
    Device,
}

/// <summary>What the pages ask the app to do.</summary>
public interface IAppActions
{
    /// <summary>Pauses or resumes this PC.</summary>
    void SetPause(PauseMode mode);

    /// <summary>Pauses or resumes any device of the network.</summary>
    void PauseDevice(string device, PauseMode mode);

    void Wake(string device);

    /// <summary>Lets a device compute until a time, whatever pauses it meanwhile; null ends that.</summary>
    void Extend(string device, DateTimeOffset? until);

    /// <summary>Opens the page of a device and asks there until when it should compute.</summary>
    void AskExtend(string device);

    /// <summary>Applies a change of language, mode or text size to everything on screen.</summary>
    void Restyle();
    void Navigate(PageKind page);

    /// <summary>Opens a job's log: beside the page "Now", or beside the history once the job is over.</summary>
    void ShowLog(Job job);

    /// <summary>Opens a terminal with pcn setup.</summary>
    void SetUp();

    /// <summary>Opens the history on the runs a filter names, such as those of one device.</summary>
    void ShowHistory(HistoryFilter filter);

    /// <summary>Opens the page of a device.</summary>
    void ShowDevice(string device);

    void Quit();
}

/// <summary>Everything a page needs, handed down from the window.</summary>
internal sealed record ViewContext(
    Palette Palette,
    Texts Texts,
    NetworkModel Model,
    PageData Data,
    SettingsService Settings,
    IAppActions Actions,
    DispatcherQueue Dispatcher);

/// <summary>A page of the window: a title row and scrolling content below it.</summary>
internal abstract class Screen : Grid
{
    protected readonly ViewContext Ctx;
    protected readonly Grid HeaderRow;
    protected readonly ScrollViewer Scroller;
    private readonly Border body = new() { Padding = new Thickness(Ui.PagePadding, 0, Ui.PagePadding, Ui.PagePadding) };
    private readonly Grid titleCell = new()
    {
        ColumnSpacing = 14,
        ColumnDefinitions = { new ColumnDefinition { Width = Parts.Auto }, new ColumnDefinition { Width = Parts.Star } },
    };
    private readonly StackPanel headerEnd = new() { Orientation = Orientation.Horizontal, Spacing = 12, VerticalAlignment = VerticalAlignment.Center };

    private readonly Dictionary<string, Latest> latest = [];

    protected Screen(ViewContext ctx, string title)
    {
        Ctx = ctx;
        RowDefinitions.Add(new RowDefinition { Height = Parts.Auto });
        RowDefinitions.Add(new RowDefinition { Height = Parts.Star });
        HeaderRow = Parts.Columns(Parts.Star, Parts.Auto);
        HeaderRow.Padding = new Thickness(Ui.PagePadding, 24, Ui.PagePadding, 16);
        HeaderRow.ColumnSpacing = 12;
        Title = Parts.Text(title, 24, FontWeights.SemiBold, ctx.Palette.Text);
        titleCell.Children.Add(Title);
        HeaderRow.Children.Add(titleCell);
        HeaderRow.Children.Add(headerEnd.At(1));
        Children.Add(HeaderRow);
        Scroller = new ScrollViewer
        {
            HorizontalScrollBarVisibility = ScrollBarVisibility.Disabled,
            VerticalScrollBarVisibility = ScrollBarVisibility.Auto,
            Content = body,
        }.At(0, 1);
        Children.Add(Scroller);
    }

    /// <summary>
    /// What scrolls under the title. The space around it scrolls along: as padding of the scroll
    /// viewer it would cut the content off above the window's edge.
    /// </summary>
    protected UIElement Body
    {
        get => body.Child;
        set => body.Child = value;
    }

    protected double BodyTop
    {
        set => body.Padding = new Thickness(Ui.PagePadding, value, Ui.PagePadding, Ui.PagePadding);
    }

    protected TextBlock Title { get; }

    protected Palette P => Ctx.Palette;
    protected Texts T => Ctx.Texts;

    /// <summary>Adds a note right after the title, e.g. what a device is doing.</summary>
    protected void AddToTitle(FrameworkElement note) => titleCell.Children.Add(note.At(1));

    /// <summary>Adds a control to the right end of the title row, e.g. the period choice.</summary>
    protected void AddToHeader(UIElement element) => headerEnd.Children.Add(element);

    /// <summary>The live state changed; redraw what depends on it. Called on the UI thread.</summary>
    public virtual void Render(NetworkState state, DateTimeOffset now)
    {
    }

    /// <summary>The page was opened, or its data went stale: load what it shows.</summary>
    public virtual void Reload()
    {
    }

    /// <summary>A job finished or a device changed while the page shows; by default it loads again.</summary>
    public virtual void Refresh() => Reload();

    /// <summary>Once a second while the window shows this page: running clocks move on.</summary>
    public virtual void Tick(DateTimeOffset now)
    {
    }

    /// <summary>The page is left; stop following anything it follows.</summary>
    public virtual void Leave()
    {
    }

    /// <summary>
    /// Runs a load on the UI thread and hands the result or the error to the page. With a
    /// <paramref name="kind"/>, an answer that arrives after the answer to a newer load of the
    /// same kind is dropped, so a quick switch from month to week ends on the week.
    /// <paramref name="unavailable"/> takes the place of <paramref name="fail"/> when the agent does
    /// not offer what was asked for.
    /// </summary>
    protected async void Load<TValue>(Func<Task<TValue>> load, Action<TValue> show, Action<string> fail, string? kind = null, Action? unavailable = null)
    {
        Latest? order = null;
        if (kind is not null && !latest.TryGetValue(kind, out order)) latest[kind] = order = new Latest();
        var ticket = order?.Next() ?? 0;
        bool Current() => order is null || order.IsCurrent(ticket);
        try
        {
            var value = await load();
            if (Current()) show(value);
        }
        catch (OperationCanceledException)
        {
        }
        catch (BackendException e) when (unavailable is not null && e.Kind == BackendErrorKind.Unavailable)
        {
            if (Current()) unavailable();
        }
        catch (Exception e) when (e is BackendException or HttpRequestException or IOException)
        {
            if (Current()) fail(T.LoadProblem(e));
        }
        catch (Exception e)
        {
            // A fault of the app itself: leave a trace, keep running, and say the page did not load.
            CrashLog.Write("load", e);
            if (Current()) fail(T.LoadProblem(e));
        }
    }

    /// <summary>A job in one line: its state, name, detail, and on the right a short note.</summary>
    protected Button CompactRow(Job job, string detail, string trailing)
    {
        var row = Parts.Columns(Parts.Auto, Parts.Star, Parts.Auto);
        row.ColumnSpacing = 10;
        row.Children.Add(new StateMark(P, Marks.Of(job.State)));
        row.Children.Add(new NameLine(Parts.Mono(Texts.JobTitle(job), 13, P.Text),
            detail.Length > 0 ? Parts.Text(detail, 13, brush: P.SecondaryText) : null, 10).At(1));
        var note = Parts.Text(trailing, 12, brush: P.SecondaryText).At(2);
        note.MaxWidth = 220 * Ui.Scale;
        row.Children.Add(note);
        var button = Parts.RowButton(row, Texts.JobName(job), P, new Thickness(6, 5, 6, 5));
        button.Margin = new Thickness(-6, 0, -6, 0);
        button.Click += (_, _) => Ctx.Actions.ShowLog(job);
        return button;
    }

    /// <summary>A line in place of content that could not be loaded, with a retry button.</summary>
    protected FrameworkElement Failure(string message)
    {
        var retry = Parts.Button(T[TextKeys.Retry], P, glyph: Glyphs.Refresh, quiet: true);
        retry.Click += (_, _) =>
        {
            Ctx.Data.Invalidate();
            Reload();
        };
        var row = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 12, VerticalAlignment = VerticalAlignment.Top };
        row.Children.Add(Parts.Wrapping(string.Format(T.Culture, T[TextKeys.LoadFailed], message), 13, P.SecondaryText));
        row.Children.Add(retry);
        return row;
    }

    /// <summary>Asks before cancelling a job, then asks the hub; a refusal is shown in a dialog.</summary>
    protected async void Cancel(Job job)
    {
        if (XamlRoot is null) return;
        var name = Texts.JobTitle(job);
        var ask = new ContentDialog
        {
            XamlRoot = XamlRoot,
            RequestedTheme = P.IsLight ? ElementTheme.Light : ElementTheme.Dark,
            Title = string.Format(T.Culture, T[TextKeys.CancelJobTitle], name),
            Content = job.Device is { } device ? string.Format(T.Culture, T[TextKeys.CancelJobBody], device) : null,
            PrimaryButtonText = T[TextKeys.CancelJobConfirm],
            CloseButtonText = T[TextKeys.CancelJobKeep],
            DefaultButton = ContentDialogButton.Close,
        };
        try
        {
            if (await ask.ShowAsync() != ContentDialogResult.Primary) return;
            try
            {
                await Ctx.Data.Api.CancelJobAsync(job.Id);
                Ctx.Data.Invalidate();
                await Ctx.Model.RefreshAsync();
            }
            catch (BackendException e)
            {
                await new ContentDialog
                {
                    XamlRoot = XamlRoot,
                    RequestedTheme = ask.RequestedTheme,
                    Title = string.Format(T.Culture, T[TextKeys.CancelJobFailed], T.LoadProblem(e)),
                    CloseButtonText = T[TextKeys.LogClose],
                }.ShowAsync();
            }
        }
        catch (Exception e) when (e is not OperationCanceledException)
        {
            // Another dialog was already open, or the window went away; nothing was cancelled.
            CrashLog.Write("cancel", e);
        }
    }
}
