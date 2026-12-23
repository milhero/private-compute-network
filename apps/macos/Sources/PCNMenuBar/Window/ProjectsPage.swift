import PCNKit
import SwiftUI

/// Each project over the last 30 days: how often it succeeds, its last runs, and where it runs fastest.
struct ProjectsScreen: View {
    @Environment(NetworkModel.self) private var model
    @Environment(PageData.self) private var data
    @Environment(\.texts) private var texts
    @State private var jobs: [Job]?
    @State private var failure: String?

    var body: some View {
        PageFrame(title: texts[.navProjects]) {
            Line(texts[.projectsPeriod], color: Palette.tertiaryText)
        } content: {
            VStack(alignment: .leading, spacing: Ui.gap) {
                if let failure {
                    FailureLine(message: failure) { data.invalidate() }
                } else if let jobs {
                    let projects = ProjectsPage.build(jobs: jobs, devices: model.devices)
                    if projects.isEmpty {
                        Wrapping(texts[.projectsEmpty], size: 13)
                    }
                    // More runs than one page holds: say that the figures come from the newest ones.
                    if jobs.count >= PageData.mostJobs {
                        Wrapping(texts.format(.projectsNewest, jobs.count.formatted(.number.locale(texts.locale))))
                    }
                    ForEach(projects) { project in
                        ProjectCard(project: project)
                    }
                }
            }
        }
        .task(id: data.revision) { await reload() }
    }

    private func reload() async {
        // From midnight, so the answer stays the same for the day's repeated visits.
        let calendar = Calendar.days(in: data.zone)
        let today = calendar.startOfDay(for: .now)
        let since = calendar.date(byAdding: .day, value: -ProjectsPage.days, to: today) ?? today
        do {
            jobs = try await data.allJobs(since: since)
            failure = nil
        } catch is CancellationError {
        } catch {
            failure = texts.loadProblem(error)
        }
    }
}

private struct ProjectCard: View {
    let project: ProjectSummary
    @Environment(\.texts) private var texts
    @Environment(\.fontScale) private var scale

    var body: some View {
        Card(spacing: 14) {
            HStack(spacing: 10) {
                Line(project.project, size: 15, weight: .semibold, mono: true)
                Spacer(minLength: 12)
                Line(project.successShare.map { texts.format(.projectsSuccess, texts.percent($0 * 100)) } ?? texts[.kpiNoJobs],
                     color: Palette.secondaryText)
                if project.failed > 0 {
                    Line(texts.format(.kpiFailed, String(project.failed)), color: Palette.failure)
                }
            }
            HStack(alignment: .top, spacing: 28) {
                medians.frame(maxWidth: .infinity, alignment: .topLeading)
                lastRuns.frame(maxWidth: .infinity, alignment: .topLeading)
            }
        }
    }

    private var medians: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Caption(texts[.projectsMedian])
                if let job = project.compared {
                    Line(job, size: 12, color: Palette.tertiaryText, mono: true)
                }
            }
            if project.medianByDevice.isEmpty {
                Line("–", size: 12.5, color: Palette.tertiaryText)
            }
            let longest = project.medianByDevice.map(\.time).max() ?? 0
            ForEach(project.medianByDevice, id: \.device) { median in
                HStack(spacing: 10) {
                    Line(median.device, size: 12.5, color: Palette.secondaryText, mono: true)
                        .frame(width: Ui.nameColumn * scale, alignment: .leading)
                    GeometryReader { geometry in
                        let share = longest > 0 ? median.time / longest : 0
                        RoundedRectangle(cornerRadius: 4, style: .continuous)
                            .fill(Palette.device(median.color, device: median.device))
                            .frame(width: max(4, geometry.size.width * share), height: 8)
                            .frame(maxHeight: .infinity, alignment: .center)
                    }
                    .frame(height: 16)
                    HStack(spacing: 6) {
                        Text(texts.length(median.time)).scaled(12.5).foregroundStyle(Palette.text)
                        if project.fastest == median.device {
                            Text(texts[.projectsFastest]).scaled(12, .medium).foregroundStyle(Palette.success)
                        }
                    }
                    .fixedSize()
                }
            }
        }
    }

    private var lastRuns: some View {
        VStack(alignment: .leading, spacing: 2) {
            Caption(texts[.projectsLastRuns]).padding(.bottom, 6)
            ForEach(project.lastRuns) { job in
                RunRow(job: job)
            }
        }
    }
}

private struct RunRow: View {
    let job: Job
    @Environment(WindowState.self) private var window
    @Environment(\.texts) private var texts
    @Environment(\.accent) private var accent

    var body: some View {
        Button { window.showLog(job) } label: {
            HStack(spacing: 10) {
                Dot(color: Palette.color(for: job.state, accent: accent))
                Line(Texts.jobTitle(job), size: 12.5, mono: true)
                Spacer(minLength: 4)
                Line(texts.place(job), size: 12, color: Palette.secondaryText, mono: true)
                    .frame(maxWidth: 160, alignment: .trailing)
                    .fixedSize(horizontal: true, vertical: false)
                Text(job.finished.map { texts.dateAndTime($0, now: .now) } ?? "")
                    .scaled(12)
                    .foregroundStyle(Palette.tertiaryText)
                    .lineLimit(1)
                    .fixedSize()
            }
        }
        .buttonStyle(RowStyle())
        .padding(.horizontal, -6)
        .help(texts.stateName(job.state))
        .accessibilityLabel(Texts.jobName(job))
    }
}
