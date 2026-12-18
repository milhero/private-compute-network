using Microsoft.UI.Dispatching;
using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using PCN.Core.Display;
using PCN.Core.LocalApi;
using PCN.Core.Models;
using PCN.Core.State;
using PCN.Tray.Services;

namespace PCN.Tray.Views;

public enum PageKind
{
    Overview,
    Jobs,
    History,
    Projects,
    Settings,
}

/// <summary>What the pages ask the app to do.</summary>
public interface IAppActions
{
    /// <summary>Pauses or resumes this PC.</summary>
    void SetPause(PauseMode mode);

    /// <summary>Pauses or resumes any device of the network.</summary>
    void PauseDevice(string device, PauseMode mode);

    void Wake(string device);

    /// <summary>Applies a change of language, mode, accent or text size to everything on screen.</summary>
    void Restyle();
    void Navigate(PageKind page);

    /// <summary>Opens the jobs page with the log of this job beside the list.</summary>
    void ShowLog(Job job);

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
    private readonly StackPanel headerEnd = new() { Orientation = Orientation.Horizontal, Spacing = 12, VerticalAlignment = VerticalAlignment.Center };

    protected Screen(ViewContext ctx, string title)
    {
        Ctx = ctx;
        RowDefinitions.Add(new RowDefinition { Height = Parts.Auto });
        RowDefinitions.Add(new RowDefinition { Height = Parts.Star });
        HeaderRow = Parts.Columns(Parts.Star, Parts.Auto);
        HeaderRow.Padding = new Thickness(Ui.PagePadding, 22, Ui.PagePadding, 18);
        HeaderRow.Children.Add(Parts.Text(title, 24, FontWeights.SemiBold, ctx.Palette.Text));
        HeaderRow.Children.Add(headerEnd.At(1));
        Children.Add(HeaderRow);
        Scroller = new ScrollViewer
        {
            HorizontalScrollBarVisibility = ScrollBarVisibility.Disabled,
            VerticalScrollBarVisibility = ScrollBarVisibility.Auto,
            Padding = new Thickness(Ui.PagePadding, 0, Ui.PagePadding, Ui.PagePadding),
        }.At(0, 1);
        Children.Add(Scroller);
    }

    protected Palette P => Ctx.Palette;
    protected Texts T => Ctx.Texts;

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

    /// <summary>Runs a load on the UI thread and hands the result or the error to the page.</summary>
    protected async void Load<T>(Func<Task<T>> load, Action<T> show, Action<string> fail)
    {
        try
        {
            var value = await load();
            show(value);
        }
        catch (BackendException e)
        {
            fail(e.Message);
        }
        catch (OperationCanceledException)
        {
        }
        catch (Exception e) when (e is HttpRequestException or IOException)
        {
            fail(e.Message);
        }
    }

    /// <summary>A calm line in place of content that could not be loaded, with a retry button.</summary>
    protected FrameworkElement Failure(string message)
    {
        var retry = Parts.Button(T[TextKeys.Retry], P, glyph: Glyphs.Refresh, quiet: true);
        retry.Click += (_, _) =>
        {
            Ctx.Data.Invalidate();
            Reload();
        };
        var row = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 12 };
        row.Children.Add(Parts.Wrapping(string.Format(T.Culture, T[TextKeys.LoadFailed], message), 12.5, P.Waiting));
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
            Content = string.Format(T.Culture, T[TextKeys.CancelJobBody], job.Device ?? "–"),
            PrimaryButtonText = T[TextKeys.CancelJobConfirm],
            CloseButtonText = T[TextKeys.CancelJobKeep],
            DefaultButton = ContentDialogButton.Close,
        };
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
                Title = string.Format(T.Culture, T[TextKeys.CancelJobFailed], e.Message),
                CloseButtonText = T[TextKeys.LogClose],
            }.ShowAsync();
        }
    }
}
