using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using PCN.Core.Display;
using PCN.Core.Models;
using PCN.Tray.Services;

namespace PCN.Tray.Views;

/// <summary>Each project over the last 30 days: how often it succeeds, its last runs, and where it runs fastest.</summary>
internal sealed class ProjectsScreen : Screen
{
    private readonly StackPanel list = new() { Spacing = Ui.Gap };

    public ProjectsScreen(ViewContext ctx) : base(ctx, ctx.Texts[TextKeys.NavProjects])
    {
        AddToHeader(Parts.Text(T[TextKeys.ProjectsPeriod], 13, brush: P.TertiaryText));
        Body = list;
    }

    public override void Reload()
    {
        // From midnight, so the answer stays cached for the day's repeated visits.
        var since = Zones.Instant(DateTime.Today.AddDays(-ProjectsPage.Days), Ctx.Data.Zone);
        Load(() => Ctx.Data.AllJobsSinceAsync(since),
            jobs =>
            {
                list.Children.Clear();
                var projects = ProjectsPage.Build(jobs, Ctx.Model.State.Devices);
                if (projects.Count == 0) list.Children.Add(Parts.Text(T[TextKeys.ProjectsEmpty], 13, brush: P.TertiaryText));
                // More runs than one page holds: say that the figures come from the newest ones.
                if (jobs.Count >= PageData.MostJobs)
                    list.Children.Add(Parts.Wrapping(string.Format(T.Culture, T[TextKeys.ProjectsNewest], jobs.Count), 12.5, P.TertiaryText));
                foreach (var project in projects) list.Children.Add(Card(project));
            },
            message =>
            {
                list.Children.Clear();
                list.Children.Add(Failure(message));
            },
            kind: "projects");
    }

    private Border Card(ProjectSummary project)
    {
        var header = Parts.Columns(Parts.Star, Parts.Auto);
        header.Children.Add(Parts.Mono(project.Project, 15, P.Text, FontWeights.SemiBold));
        var share = project.SuccessShare is { } s
            ? string.Format(T.Culture, T[TextKeys.ProjectsSuccess], T.Percent(s * 100))
            : T[TextKeys.KpiNoJobs];
        var right = Parts.Stack(10, Orientation.Horizontal, Parts.Text(share, 13, brush: P.SecondaryText));
        if (project.Failed > 0)
            right.Children.Add(Parts.Text(string.Format(T.Culture, T[TextKeys.KpiFailed], project.Failed), 13, brush: P.Failure));
        header.Children.Add(right.At(1));

        var body = Parts.Columns(Parts.Star, Parts.Star);
        body.ColumnSpacing = 28;
        body.Children.Add(Medians(project).At(0));
        body.Children.Add(LastRuns(project).At(1));
        return Parts.Card(P, Parts.Stack(14, Orientation.Vertical, header, body));
    }

    private StackPanel Medians(ProjectSummary project)
    {
        var stack = new StackPanel { Spacing = 8 };
        var caption = Parts.Stack(8, Orientation.Horizontal, Parts.Caption(T[TextKeys.ProjectsMedian], P));
        if (project.Compared is { } job) caption.Children.Add(Parts.Mono(job, 12, P.TertiaryText));
        stack.Children.Add(caption);
        if (project.MedianByDevice.Count == 0) stack.Children.Add(Parts.Text("–", 12.5, brush: P.TertiaryText));
        var max = project.MedianByDevice.Count == 0 ? TimeSpan.Zero : project.MedianByDevice.Max(d => d.Time);
        foreach (var median in project.MedianByDevice)
        {
            var row = Parts.Columns(Parts.Px(80), Parts.Star, Parts.Auto);
            row.ColumnSpacing = 10;
            row.Children.Add(Parts.Mono(median.Device, 12.5, P.SecondaryText).At(0));
            var track = new Grid { Height = 8, VerticalAlignment = VerticalAlignment.Center }.At(1);
            track.ColumnDefinitions.Add(new ColumnDefinition { Width = Parts.Stars(Math.Max(0.02, max > TimeSpan.Zero ? median.Time / max : 0)) });
            track.ColumnDefinitions.Add(new ColumnDefinition { Width = Parts.Stars(Math.Max(0, max > TimeSpan.Zero ? 1 - median.Time / max : 1)) });
            track.Children.Add(new Border { Background = P.Device(median.Color, median.Device), CornerRadius = new CornerRadius(4) });
            row.Children.Add(track);
            var label = Parts.Stack(6, Orientation.Horizontal, Parts.Text(T.Length(median.Time), 12.5, brush: P.Text));
            if (project.Fastest == median.Device) label.Children.Add(Parts.Text(T[TextKeys.ProjectsFastest], 12, FontWeights.Medium, P.Success));
            row.Children.Add(label.At(2));
            stack.Children.Add(row);
        }
        return stack;
    }

    private StackPanel LastRuns(ProjectSummary project)
    {
        var stack = new StackPanel { Spacing = 2 };
        stack.Children.Add(Parts.Caption(T[TextKeys.ProjectsLastRuns], P));
        foreach (var job in project.LastRuns)
        {
            var row = Parts.Columns(Parts.Auto, Parts.Star, Parts.Auto, Parts.Auto);
            row.ColumnSpacing = 10;
            row.Children.Add(Parts.Dot(P.For(job.State)).At(0));
            row.Children.Add(Parts.Mono(Texts.JobTitle(job), 12.5, P.Text).At(1));
            var device = Parts.Mono(T.Place(job), 12, P.SecondaryText).At(2);
            device.MaxWidth = 160 * Ui.Scale;
            row.Children.Add(device);
            row.Children.Add(Parts.Text(job.Finished is { } at ? T.DateAndTime(at, DateTimeOffset.Now) : "", 12, brush: P.TertiaryText).At(3));
            var button = Parts.RowButton(row, Texts.JobName(job), P, new Thickness(6, 5, 6, 5));
            button.Margin = new Thickness(-6, 0, -6, 0);
            ToolTipService.SetToolTip(button, T.StateName(job.State));
            button.Click += (_, _) => Ctx.Actions.ShowLog(job);
            stack.Children.Add(button);
        }
        return stack;
    }
}
