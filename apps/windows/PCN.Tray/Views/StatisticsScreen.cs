using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using PCN.Core.Display;
using PCN.Core.Models;
using PCN.Core.State;

namespace PCN.Tray.Views;

/// <summary>
/// How much the devices were used today, in the last days or ever: jobs, compute time and what
/// came of them, over time, per device and per project.
/// </summary>
internal sealed class StatisticsScreen : Screen
{
    private const int MostRows = 8;
    private readonly Segmented span;
    private readonly FigureCards figures;
    private readonly StackPanel chart = new() { Spacing = 14 };
    private readonly StackPanel devices = new() { Spacing = 14 };
    private readonly StackPanel projects = new() { Spacing = 14 };
    private readonly StackPanel page;

    /// <summary>An answer with the span it is for: while the next one loads, the page keeps showing this one.</summary>
    private (StatisticsSpan Span, Stats Devices, Stats Projects)? loaded;
    private DateTime loadedDay;
    private string shown = "";

    public StatisticsScreen(ViewContext ctx) : base(ctx, ctx.Texts[TextKeys.NavStatistics])
    {
        span = new Segmented(P, T[TextKeys.NavStatistics], Enum.GetValues<StatisticsSpan>().Select(T.SpanName).ToArray());
        span.Select((int)StatisticsSpan.SevenDays, raise: false);
        span.SelectionChanged += (_, _) => Reload();
        AddToHeader(span);
        figures = new FigureCards(P);
        var columns = Parts.Columns(Parts.Star, Parts.Star);
        columns.ColumnSpacing = Ui.Gap;
        columns.Children.Add(Parts.Card(P, devices).At(0));
        columns.Children.Add(Parts.Card(P, projects).At(1));
        page = Parts.Stack(Ui.Gap, Orientation.Vertical, figures, Parts.Card(P, chart), columns);
    }

    public override void Reload()
    {
        var now = DateTimeOffset.Now;
        var wanted = (StatisticsSpan)span.Selected;
        loadedDay = Today(now);
        Load(() => Ctx.Data.StatisticsAsync(wanted, now),
            stats =>
            {
                loaded = (wanted, stats.Devices, stats.Projects);
                shown = "";
                Render(Ctx.Model.State, DateTimeOffset.Now);
            },
            message =>
            {
                loaded = null;
                shown = "";
                Body = Failure(message);
            },
            kind: "statistics");
    }

    private DateTime Today(DateTimeOffset now) => TimeZoneInfo.ConvertTime(now, Ctx.Data.Zone).Date;

    /// <summary>After midnight the day is new.</summary>
    public override void Tick(DateTimeOffset now)
    {
        if (Today(now) != loadedDay) Reload();
    }

    public override void Render(NetworkState state, DateTimeOffset now)
    {
        if (loaded is not { } answer) return;
        // Of the live state only the devices' names and colours show here.
        var key = string.Join(",", state.Devices.Select(d => d.Name + d.Color + d.RunsJobs));
        if (key == shown) return;
        shown = key;
        var model = Statistics.Build(answer.Span, answer.Devices, answer.Projects, state.Devices, now, Ctx.Data.Zone);
        figures.Show(Figures(model));
        RenderChart(model);
        RenderUsage(devices, T[TextKeys.Devices], model.Devices, model, u => P.Device(u.Color, u.Name),
            u => new HistoryFilter(null, u.Name, null, HistoryFilter.RangeOf(model.Span)));
        RenderUsage(projects, T[TextKeys.NavProjects], model.Projects, model, _ => P.SecondaryText,
            u => new HistoryFilter(u.Name, null, null, HistoryFilter.RangeOf(model.Span)));
        if (!ReferenceEquals(Body, page)) Body = page;
    }

    private IEnumerable<Figure> Figures(StatisticsModel model)
    {
        var none = T[TextKeys.KpiNoJobs];
        yield return new Figure(T[TextKeys.Jobs], model.Jobs.ToString("N0", T.Culture), T.JobsDetail(model));
        yield return new Figure(T[TextKeys.KpiComputed], model.Compute > TimeSpan.Zero ? T.Length(model.Compute) : "–",
            model.Jobs > 0 ? string.Format(T.Culture, T[TextKeys.StatsPerJob], T.Length(model.Compute / model.Jobs)) : none);
        var success = model.Success;
        yield return success.Counted == 0
            ? new Figure(T[TextKeys.KpiSucceeded], "–", none)
            : new Figure(T[TextKeys.KpiSucceeded], T.Percent((double)success.Succeeded / success.Counted * 100),
                success.Failed == 0 ? T[TextKeys.KpiNoneFailed] : string.Format(T.Culture, T[TextKeys.KpiFailed], success.Failed),
                success.Failed > 0 ? P.Failure : null);
        if (model.Saved is { } saved)
            yield return new Figure(T[TextKeys.KpiFaster], T.Length(saved.Time), T[TextKeys.KpiFasterDetail]);
    }

    private void RenderChart(StatisticsModel model)
    {
        chart.Children.Clear();
        var header = Parts.Columns(Parts.Auto, Parts.Star, Parts.Auto);
        header.ColumnSpacing = 14;
        header.Children.Add(Parts.Text(T.StatisticsTitle(model), 13, FontWeights.Medium, P.SecondaryText).At(0));
        if (T.Busiest(model) is { } busiest) header.Children.Add(Parts.Text(busiest, 12, brush: P.TertiaryText).At(1));
        header.Children.Add(StackedBars.Legend(model.Chart, P).At(2));
        chart.Children.Add(header);
        chart.Children.Add(new StackedBars(model.Chart, P, T, model.Unit));
    }

    /// <summary>The rows of one kind; past eight the rest is only counted.</summary>
    private void RenderUsage(StackPanel panel, string title, IReadOnlyList<Usage> rows, StatisticsModel model, Func<Usage, Brush> color, Func<Usage, HistoryFilter> filter)
    {
        panel.Children.Clear();
        panel.Children.Add(Parts.Text(title, 13, FontWeights.Medium, P.SecondaryText));
        if (rows.Count == 0) panel.Children.Add(Parts.Text(T[TextKeys.KpiNoJobs], 12.5, brush: P.TertiaryText));
        foreach (var row in rows.Take(MostRows))
        {
            var content = Row(row, T.UsageDetail(row, model), color(row));
            // An unused device has no runs to show, so its row is no button.
            if (row.Jobs == 0)
            {
                panel.Children.Add(content);
                continue;
            }
            var button = Parts.RowButton(content, row.Name, P, new Thickness(6));
            button.Margin = new Thickness(-6);
            ToolTipService.SetToolTip(button, T[TextKeys.StatsShowRuns]);
            button.Click += (_, _) => Ctx.Actions.ShowHistory(filter(row));
            panel.Children.Add(button);
        }
        if (rows.Count > MostRows) panel.Children.Add(Parts.Text(T.MoreRows(rows.Count - MostRows), 12, brush: P.TertiaryText));
    }

    /// <summary>A device or project: how many jobs and how long, and below it its share as a bar.</summary>
    private StackPanel Row(Usage usage, string detail, Brush color)
    {
        var top = Parts.Columns(Parts.Star, Parts.Auto);
        top.ColumnSpacing = 8;
        top.Children.Add(new NameLine(Parts.Mono(usage.Name, 12.5, P.Text),
            detail.Length > 0 ? Parts.Text(detail, 12, brush: P.TertiaryText) : null).At(0));
        if (usage.Jobs > 0)
            top.Children.Add(Parts.Text(T.JobCount(usage.Jobs) + Texts.Separator + T.Length(usage.Compute), 12.5, brush: P.Text).At(1));

        var track = new Grid { Height = 6, Background = P.Selection, CornerRadius = new CornerRadius(3), VerticalAlignment = VerticalAlignment.Center };
        if (usage.Share > 0)
        {
            var share = Math.Max(0.01, usage.Share);
            track.ColumnDefinitions.Add(new ColumnDefinition { Width = Parts.Stars(share), MinWidth = 6 });
            track.ColumnDefinitions.Add(new ColumnDefinition { Width = Parts.Stars(1 - share) });
            track.Children.Add(new Border { Background = color, CornerRadius = new CornerRadius(3) });
        }
        var percent = Parts.Text(T.Percent(usage.Share * 100), 12, brush: P.TertiaryText).At(1);
        percent.MinWidth = 40 * Ui.Scale;
        percent.TextAlignment = TextAlignment.Right;
        var bottom = Parts.Columns(Parts.Star, Parts.Auto);
        bottom.ColumnSpacing = 10;
        bottom.Children.Add(track.At(0));
        bottom.Children.Add(percent);
        return Parts.Stack(7, Orientation.Vertical, top, bottom);
    }
}
