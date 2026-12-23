using System.Globalization;
using System.Text.RegularExpressions;
using PCN.Core.LocalApi;
using PCN.Core.Models;
using PCN.Core.State;
using K = PCN.Core.Display.TextKeys;

namespace PCN.Core.Display;

/// <summary>
/// Every sentence and number the window, the tray tooltip and the notifications show, decided
/// here so it can be tested. The words come from <see cref="IStrings"/>; numbers, dates and times
/// follow <see cref="Culture"/>.
/// </summary>
public sealed partial class Texts(IStrings strings, CultureInfo? culture = null, TimeZoneInfo? timeZone = null)
{
    public const string Separator = " · "; // " · "

    public CultureInfo Culture { get; } = culture ?? CultureInfo.CurrentCulture;
    private readonly TimeZoneInfo zone = timeZone ?? TimeZoneInfo.Local;

    /// <summary>The plain string for a key.</summary>
    public string this[string key] => strings.Get(key);

    private string Format(string key, params object[] args) => string.Format(Culture, strings.Get(key), args);

    // MARK: Header and tray

    public string HeaderTitle(NetworkState s) => this[s.Connection switch
    {
        ConnectionState.Starting => K.HeaderConnecting,
        ConnectionState.NotConfigured => s.Setup == SetupState.SendsOnly ? K.HeaderSendsOnly : K.HeaderNoAgent,
        ConnectionState.AgentUnreachable => K.HeaderAgentNotRunning,
        ConnectionState.Unauthorized => K.HeaderAccessDenied,
        ConnectionState.AgentError => K.HeaderAgentError,
        _ => s.TrayState switch
        {
            TrayState.Computing => K.HeaderComputing,
            TrayState.Paused => K.HeaderPaused,
            TrayState.Blocked => K.HeaderBlocked,
            TrayState.HubUnreachable => K.HeaderHubUnreachable,
            TrayState.AgentNotRunning => K.HeaderAgentNotRunning,
            _ => K.HeaderReady,
        },
    }];

    public string HeaderSubtitle(NetworkState s)
    {
        switch (s.Connection)
        {
            case ConnectionState.Starting: return this[K.SubtitleConnecting];
            case ConnectionState.NotConfigured:
                return this[s.Setup switch
                {
                    SetupState.Ready => K.SubtitleNotJoined,
                    SetupState.SendsOnly => K.SubtitleSendsOnly,
                    _ => K.SubtitleNoAgent,
                }];
            case ConnectionState.AgentUnreachable: return this[K.SubtitleAgentNotRunning];
            case ConnectionState.Unauthorized: return this[K.SubtitleAccessDenied];
            case ConnectionState.AgentError: return this[K.SubtitleAgentError];
        }
        switch (s.TrayState)
        {
            case TrayState.Computing:
                var jobs = ThisDeviceJobs(s);
                if (jobs.Count == 0) return this[K.SubtitleComputing];
                var name = JobName(jobs[0]);
                if (s.Paused == PauseMode.AfterJob) return Format(K.SubtitlePausesAfter, name);
                return WithMore(name, jobs.Count - 1);
            case TrayState.Paused:
                return this[K.SubtitlePaused];
            case TrayState.Blocked:
                return Reason(s.ThisDevice?.BlockedReason, s.ThisDevice?.Blocked);
            case TrayState.HubUnreachable:
                return s.LastHubUpdate is { } last
                    ? Format(K.SubtitleLastKnown, TimeOfDay(last))
                    : this[K.SubtitleJobsContinue];
            case TrayState.AgentNotRunning:
                return this[K.SubtitleAgentNotRunning];
            default:
                return this[K.SubtitleReady];
        }
    }

    /// <summary>The tray icon's tooltip, e.g. "Private Compute Network: Computing". Windows cuts it at 127 characters.</summary>
    public string ToolTip(NetworkState s)
    {
        var text = Format(K.ToolTip, HeaderTitle(s));
        return text.Length <= 127 ? text : text[..127];
    }

    /// <summary>This PC's jobs: from the agent's status, else from the hub's device list.</summary>
    private static IReadOnlyList<Job> ThisDeviceJobs(NetworkState s)
    {
        if (s.ThisDevice is { Running.Count: > 0 } me) return me.Running;
        return s.ThisDeviceEntry?.Running.Select(s.JobById).OfType<Job>().ToList() ?? [];
    }

    // MARK: Devices

    public string DevicesSummary(IReadOnlyCollection<Device> devices) =>
        Format(K.DevicesOnline, devices.Count(d => d.Online), devices.Count);

    public string DeviceStatus(Device device, NetworkState s, DateTimeOffset now)
    {
        switch (DeviceActivities.Of(device))
        {
            case DeviceActivity.Computing:
                var job = device.Running.Select(s.JobById).OfType<Job>().FirstOrDefault();
                if (job is null) return this[K.DeviceComputing];
                return WithMore(JobName(job), device.Running.Count - 1);
            case DeviceActivity.Paused:
                return this[K.DevicePaused];
            case DeviceActivity.Blocked:
                return Reason(device.BlockedReason, device.Blocked);
            case DeviceActivity.Offline:
                return device.LastSeen is { } seen ? Format(K.DeviceOfflineSince, Ago(seen, now)) : this[K.DeviceOffline];
            default:
                return this[K.DeviceReady];
        }
    }

    /// <summary>The device's busiest part: "CPU 24 %" or "GPU 100 %".</summary>
    public string LoadLabel(DeviceLoad load) => Format(load.Busiest.IsGpu ? K.Gpu : K.Cpu, Percent(load.Busiest.Percent));

    /// <summary>Both parts, for the pointer: "CPU 24 % · GPU 100 %".</summary>
    public string LoadDetail(DeviceLoad load) =>
        Format(K.Cpu, Percent(load.CpuPercent)) + (load.GpuPercent is { } gpu ? Separator + Format(K.Gpu, Percent(gpu)) : "");

    // MARK: Jobs

    /// <summary>The job's label, or its ID when it has no name.</summary>
    public static string JobTitle(Job job) => job.Spec.Label is { Length: > 0 } label ? label : job.Id;

    /// <summary>"build · web": the job and its project.</summary>
    public static string JobName(Job job) =>
        job.Spec.Project.Length > 0 ? JobTitle(job) + Separator + job.Spec.Project : JobTitle(job);

    public string RunningJobLocation(Job job) => (job.Spec.Project, job.Device) switch
    {
        ({ Length: > 0 } project, { } device) => Format(K.JobOnDevice, project, device),
        (_, { } device) => device,
        var (project, _) => project,
    };

    /// <summary>The running clock ("3:09"), or "Preparing" before the job started.</summary>
    public string RunningJobClock(Job job, DateTimeOffset now) =>
        job.Elapsed(now) is { } elapsed ? Clock(elapsed) : this[K.Preparing];

    /// <summary>
    /// "about 4 min left" while a started job is within its forecast, "longer than expected" once it
    /// runs past it; without a forecast or before the start "limit 30 min"; else nothing.
    /// </summary>
    public string? RunningJobDetail(Job job, DateTimeOffset now)
    {
        if (job.Remaining(now) is { } remaining) return Format(K.AboutLeft, Length(remaining));
        if (job.PastForecast(now)) return this[K.LongerThanExpected];
        if (job.Spec.Timeout is { } timeout) return Format(K.Limit, Length(timeout));
        return null;
    }

    /// <summary>
    /// When an open job would be done on each device, best first:
    /// "pc 18 min (waits 9 min) · mac 25 min (wakes up) · not on vps". A running job lists only the
    /// other devices: "elsewhere: mac 14 min · not on vps". Null when there is nothing to say.
    /// </summary>
    public string? JobEstimates(Job job)
    {
        var estimates = EstimatesToShow(job);
        var parts = estimates.Where(e => e.Eligible).Select(EstimateText).ToList();
        var notOn = estimates.Where(e => !e.Eligible).Select(e => e.Device).ToList();
        if (notOn.Count > 0) parts.Add(Format(K.EstimateNotOn, string.Join(", ", notOn)));
        if (parts.Count == 0) return null;
        var text = string.Join(Separator, parts);
        return job.State.IsActive() ? Format(K.EstimateElsewhere, text) : text;
    }

    /// <summary>Why the devices after "not on" cannot take the job, one per line: "vps: Too few CPUs".</summary>
    public string? JobEstimateReasons(Job job)
    {
        var lines = EstimatesToShow(job)
            .Where(e => !e.Eligible && e.Reason is not null)
            .Select(e => e.Device + ": " + Reason(e.ReasonCode, e.Reason))
            .ToList();
        return lines.Count > 0 ? string.Join("\n", lines) : null;
    }

    /// <summary>All devices for a queued job; for a running job only those it does not run on.</summary>
    private static List<DeviceEstimate> EstimatesToShow(Job job)
    {
        if (job.State == JobState.Queued) return job.Estimates.ToList();
        if (job.State.IsActive()) return job.Estimates.Where(e => e.Device != job.Device).ToList();
        return [];
    }

    /// <summary>"pc 18 min", with "(waits 9 min)" when the device is busy or "(wakes up)" when it sleeps.</summary>
    private string EstimateText(DeviceEstimate e)
    {
        var text = e.Finish is { } finish ? e.Device + " " + MinutesUp(finish) : e.Device;
        if (e.Wake is not null) return Format(K.EstimateWakesUp, text);
        if (e.Busy && e.Wait is { } wait) return Format(K.EstimateWaits, text, MinutesUp(wait));
        return text;
    }

    /// <summary>Why a queued job has no device yet, in the app's language; null when the hub gave no reason.</summary>
    public string? WaitingReason(Job job) =>
        job.WaitingReason is null && string.IsNullOrWhiteSpace(job.Waiting) ? null : Reason(job.WaitingReason, job.Waiting);

    public string StateName(JobState state) => this["State_" + state];

    /// <summary>The device of a job, or "Reused" for one that took an earlier result.</summary>
    public string Place(Job job) => job.Device ?? (job.Reused is not null ? this[K.Reused] : "–");

    // MARK: Settings

    /// <summary>"4 of 16 cores".</summary>
    public string OfCores(int value, int cores) => Format(K.OfCores, value, cores);

    /// <summary>
    /// "8 GB of 24 GB", inside WSL "8 GB of 24 GB for WSL", with the PC's own memory where it is
    /// known: the slider ends at WSL's share, not at what the PC has.
    /// </summary>
    /// <remarks>
    /// The total is rounded up to whole gigabytes: WSL and the firmware keep back a few hundred
    /// megabytes, and the amount people set and know is the round one.
    /// </remarks>
    public string OfMemory(long value, long total, bool wsl, long host = 0)
    {
        const long gib = 1L << 30;
        long Whole(long bytes) => bytes >= 4 * gib ? (bytes + gib - 1) / gib * gib : bytes;
        if (wsl && host > total) return Format(K.OfMemoryWslHost, Bytes(value), Bytes(Whole(total)), Bytes(Whole(host)));
        return Format(wsl ? K.OfMemoryWsl : K.OfMemory, Bytes(value), Bytes(Whole(total)));
    }

    public string ModeName(WhileActive mode) => this["Mode_" + mode];

    public string ModeDetail(WhileActive mode) => this["Mode_" + mode + "_Detail"];

    /// <summary>The name of an accent or device colour; the token name if none is known.</summary>
    public string ColorName(string color) => strings.Get("Color_" + color) is var name && name != "Color_" + color ? name : color;

    /// <summary>Why a page could not load, in words for the person in front of it.</summary>
    public string LoadProblem(Exception error) => error switch
    {
        // The hub's own refusals, passed on by the agent, say what was wrong in their code.
        BackendException { Code: "not_wakeable" } => this[TextKeys.LoadNotWakeable],
        BackendException { Code: "busy" } => this[TextKeys.LoadBusy],
        BackendException { Code: "forbidden" } => this[TextKeys.LoadForbidden],
        BackendException { Code: "not_found" } => this[TextKeys.LoadNotFound],
        BackendException { Code: "conflict" } => this[TextKeys.LoadConflict],
        BackendException { Code: "name_taken" } => this[TextKeys.LoadNameTaken],
        BackendException { Kind: BackendErrorKind.HubUnreachable } => this[TextKeys.LoadHubUnreachable],
        BackendException { Kind: BackendErrorKind.AgentUnreachable or BackendErrorKind.NotConfigured } => this[TextKeys.LoadAgentUnreachable],
        BackendException { Kind: BackendErrorKind.Unauthorized } => this[TextKeys.LoadUnauthorized],
        BackendException { Kind: BackendErrorKind.Unavailable } => this[TextKeys.LoadUnavailable],
        BackendException { Kind: BackendErrorKind.InvalidResponse } => this[TextKeys.LoadInvalid],
        BackendException { Status: 400 } => this[TextKeys.LoadRefused],
        BackendException e => string.Format(Culture, this[TextKeys.LoadServer], e.Status?.ToString(Culture) ?? e.Code ?? "?"),
        _ => this[TextKeys.LoadAgentUnreachable],
    };

    /// <summary>
    /// "Not saved: must be from 1 to 10". The agent says per field what it allows; its known
    /// wordings are translated, others are shown as sent, the way reasons are.
    /// </summary>
    public string SettingRefused(Exception error, string field) =>
        Format(K.SettingRefused, error is BackendException { Fields: var fields } && fields.TryGetValue(field, out var message)
            ? FieldProblem(message)
            : LoadProblem(error));

    /// <summary>What the agent allows for a field, from its message.</summary>
    public string FieldProblem(string message)
    {
        var text = message.Trim();
        if (FieldRange().Match(text) is { Success: true } range)
            return Format(K.FieldRange, range.Groups[1].Value, range.Groups[2].Value);
        if (FieldAtMost().Match(text) is { Success: true } most)
            return Format(K.FieldAtMost, HumanBytes(most.Groups[1].Value), HumanBytes(most.Groups[2].Value), HumanBytes(most.Groups[3].Value));
        if (FieldAtLeast().Match(text) is { Success: true } least)
            return Format(K.FieldAtLeast, HumanBytes(least.Groups[1].Value));
        if (FieldOneOf().Match(text) is { Success: true } oneOf)
            return Format(K.FieldOneOf, oneOf.Groups[1].Value);
        if (text == "no GPU found on this device") return this[K.FieldNoGpu];
        return text.Length == 0 ? text : char.ToUpper(text[0], Culture) + text[1..];
    }

    [GeneratedRegex(@"^must be from (\d+) to (\d+)$", RegexOptions.CultureInvariant)]
    private static partial Regex FieldRange();

    [GeneratedRegex(@"^must be at least (.+)$", RegexOptions.CultureInvariant)]
    private static partial Regex FieldAtLeast();

    [GeneratedRegex(@"^must be at most (.+?), (.+?) less than the (.+?) this device has$", RegexOptions.CultureInvariant)]
    private static partial Regex FieldAtMost();

    [GeneratedRegex(@"^must be one of (.+)$", RegexOptions.CultureInvariant)]
    private static partial Regex FieldOneOf();

    /// <summary>"+3 vs. yesterday", "−2 vs. last week", "±0 vs. last month".</summary>
    public string Delta(int delta, Period period)
    {
        var number = Math.Abs(delta).ToString(Culture);
        var signed = delta > 0 ? "+" + number : delta < 0 ? "\u2212" + number : "\u00B1" + number;
        return Format(period switch { Period.Today => K.DeltaToday, Period.Week => K.DeltaWeek, _ => K.DeltaMonth }, signed);
    }

    /// <summary>The label under a chart bar: the hour ("14"), the weekday ("Mo") or, for a month, the day ("7").</summary>
    public string BarLabel(DateTimeOffset start, StatsBucket bucket, bool month = false)
    {
        var local = TimeZoneInfo.ConvertTime(start, zone);
        if (bucket == StatsBucket.Hour) return local.Hour.ToString(Culture);
        if (month) return local.Day.ToString(Culture);
        return Culture.DateTimeFormat.GetAbbreviatedDayName(local.DayOfWeek).TrimEnd('.');
    }

    /// <summary>The label under a bar of the given unit.</summary>
    public string BarLabel(DateTimeOffset start, BarUnit unit) => unit switch
    {
        BarUnit.Hour => BarLabel(start, StatsBucket.Hour),
        BarUnit.Weekday => BarLabel(start, StatsBucket.Day),
        BarUnit.Day => BarLabel(start, StatsBucket.Day, month: true),
        BarUnit.Week => DayAndMonth(TimeZoneInfo.ConvertTime(start, zone)),
        _ => Culture.DateTimeFormat.GetAbbreviatedMonthName(TimeZoneInfo.ConvertTime(start, zone).Month).TrimEnd('.'),
    };

    /// <summary>What a bar covers, for the pointer.</summary>
    public string BarSpan(DateTimeOffset start, BarUnit unit) => unit switch
    {
        BarUnit.Week => Format(K.StatsFrom, Day(start)),
        BarUnit.Month => TimeZoneInfo.ConvertTime(start, zone).ToString("Y", Culture),
        _ => BarLabel(start, unit),
    };

    /// <summary>"07.12." or "12/07": the short date of the user's format without its year.</summary>
    private string DayAndMonth(DateTimeOffset local)
    {
        var date = Culture.DateTimeFormat;
        var parts = date.ShortDatePattern.Split(date.DateSeparator, StringSplitOptions.RemoveEmptyEntries);
        var pattern = string.Join(date.DateSeparator, parts.Where(p => !p.Contains('y')).Select(p => p.Trim().StartsWith('d') ? "dd" : "MM"));
        return local.ToString(date.DateSeparator == "." ? pattern + "." : pattern, Culture);
    }

    /// <summary>A date without the time in the user's format, e.g. "18.12.2026".</summary>
    public string Day(DateTimeOffset time) => TimeZoneInfo.ConvertTime(time, zone).ToString("d", Culture);

    // MARK: A device's page

    public string SpanName(DeviceSpan span) => span switch
    {
        DeviceSpan.Hour => this[K.DeviceSpanHour],
        DeviceSpan.Day => this[K.DeviceSpanDay],
        _ => SpanName(StatisticsSpan.SevenDays),
    };

    /// <summary>What the device has and how much of it is in use now; nothing while it is away.</summary>
    public IReadOnlyList<(string Title, string Value, string Detail)> DeviceFigures(Device device)
    {
        if (!device.Online) return [];
        var load = device.Load;
        string Details(params string?[] parts) => string.Join(Separator, parts.OfType<string>());
        var figures = new List<(string, string, string)>
        {
            (this[K.DeviceProcessor], Percent(load.CpuPercent),
                Details(load.Cores > 0 ? Format(K.DeviceCores, load.Cores) : null, Measured("cpu_temp", load.CpuTemperature))),
        };
        if (load.GpuPercent is { } gpu)
            figures.Add((this[K.DeviceGraphics], Percent(gpu), Details(Measured("gpu_temp", load.GpuTemperature), Measured("gpu_watts", load.GpuWatts))));
        if (load.Memory.Total > 0)
            figures.Add((this[K.DeviceMemoryFree], Bytes(load.Memory.Free), Details(Format(K.DeviceOf, Bytes(load.Memory.Total)))));
        if (load.DiskFree > 0)
            figures.Add((this[K.DeviceDiskFree], Bytes(load.DiskFree), Details(load.CacheUsed > 0 ? Format(K.DeviceCache, Bytes(load.CacheUsed)) : null)));
        return figures;
    }

    private string? Measured(string sensor, double? value) => value is { } v ? SensorValue(sensor, v) : null;

    /// <summary>What jobs may use of the device, one title and value per row.</summary>
    public IReadOnlyList<(string Title, string Value)> DeviceLimits(Device device)
    {
        var limits = device.Limits;
        var cores = limits.Cpus.ToString("0.#", Culture);
        return
        [
            (this[K.DeviceLimitCores], device.Load.Cores > 0 ? Format(K.DeviceOfTotal, cores, device.Load.Cores) : cores),
            (this[K.DeviceMemory], Bytes(limits.Memory)),
            (this[K.DeviceGraphics], this[limits.Gpu ? K.DeviceYes : K.DeviceNo]),
            (this[K.DeviceLimitJobs], JobCount(limits.MaxJobs)),
            (this[K.NavProjects], device.Projects.Count > 0 ? string.Join(", ", device.Projects) : this[K.DeviceAllProjects]),
        ];
    }

    /// <summary>What the hub found out about how long jobs take on the device, the strongest first.</summary>
    public IReadOnlyList<string> DeviceSlows(Device device, DeviceMeasurements measured)
    {
        var lines = new List<string>();
        // These lines wrap; a number stays together with its unit.
        static string Whole(string value) => value.Replace(' ', '\u00a0');
        // A device that takes one job at a time never has two side by side.
        if (device.Limits.MaxJobs != 1 && measured is { Runs: > 0, Slowdown: >= 0.05 }) lines.Add(Format(K.DeviceBeside, Whole(Percent(100 * measured.Slowdown))));
        lines.AddRange(measured.Influences.Where(i => Math.Abs(i.Effect) >= 0.01).OrderByDescending(i => Math.Abs(i.Effect)).Take(3).Select(i =>
            Format(i.Effect > 0 ? K.DeviceLonger : K.DeviceShorter, SensorName(i.Sensor),
                Whole(SensorValue(i.Sensor, i.Mean + i.Spread)), Whole(SensorValue(i.Sensor, i.Mean)), Whole(Percent(100 * Math.Abs(i.Effect))))));
        if (lines.Count == 0) lines.Add(Format(K.DeviceNothingSlows, measured.Runs));
        return lines;
    }

    /// <summary>A measured value in words; one this version does not know keeps the hub's name.</summary>
    public string SensorName(string sensor)
    {
        var key = "Sensor_" + sensor;
        var name = this[key];
        return name == key ? sensor.Replace('_', ' ') : name;
    }

    /// <summary>A measured value with the unit its name implies.</summary>
    public string SensorValue(string sensor, double value)
    {
        string Whole() => Math.Round(value, MidpointRounding.AwayFromZero).ToString("N0", Culture);
        if (sensor.EndsWith("_percent", StringComparison.Ordinal)) return Percent(value);
        if (sensor.EndsWith("_temp", StringComparison.Ordinal)) return Format(K.DeviceCelsius, Whole());
        if (sensor.EndsWith("_mhz", StringComparison.Ordinal)) return Format(K.DeviceMegahertz, Whole());
        if (sensor.EndsWith("_watts", StringComparison.Ordinal)) return Format(K.DeviceWatts, Whole());
        return sensor switch
        {
            "disk_read" or "disk_write" or "net_in" or "net_out" or "swap_io" => Format(K.DevicePerSecond, Bytes((long)value)),
            "mem_free" or "mem_cached" or "host_mem_free" or "swap_used" or "disk_free" or "gpu_mem_used" => Bytes((long)value),
            _ => value.ToString("0.#", Culture),
        };
    }

    /// <summary>The name of a curve in the legend.</summary>
    public string CurveName(string sensor) =>
        sensor == DevicePage.Memory ? this[K.DeviceMemory] : sensor.StartsWith("gpu", StringComparison.Ordinal) ? "GPU" : "CPU";

    public string CurveTick(DeviceSpan span, DateTimeOffset at) => span == DeviceSpan.Week ? BarLabel(at, BarUnit.Weekday) : TimeOfDay(at);

    /// <summary>One step of the curves, for the pointer: "14:20: CPU 24 % · GPU 100 %". Null where nothing was measured.</summary>
    public string? CurveTip(DeviceCurves curves, IReadOnlyList<Curve> lines, int step)
    {
        var parts = lines.Where(l => l.Points[step] is not null)
            .Select(l => CurveName(l.Sensor) + " " + (l.Sensor == DevicePage.Memory ? Percent(l.Points[step]!.Value) : SensorValue(l.Sensor, l.Points[step]!.Value))).ToList();
        if (parts.Count == 0) return null;
        var at = curves.Start + curves.Step * step;
        return (curves.Span == DeviceSpan.Week ? BarLabel(at, BarUnit.Weekday) + " " : "") + TimeOfDay(at) + ": " + string.Join(Separator, parts);
    }

    // MARK: Statistics

    public string SpanName(StatisticsSpan span) => span switch
    {
        StatisticsSpan.Today => this[K.PeriodToday],
        StatisticsSpan.All => this[K.SpanAll],
        _ => Format(K.SpanDays, Statistics.DaysOf(span) ?? 0),
    };

    public string JobCount(int count) => count == 1 ? this[K.StatsOneJob] : Format(K.StatsJobCount, count.ToString("N0", Culture));

    /// <summary>"Compute time today", "… in the last 7 days" or "… since 17.12.2026".</summary>
    public string StatisticsTitle(StatisticsModel model) => model.Span switch
    {
        StatisticsSpan.Today => this[K.ChartToday],
        StatisticsSpan.All => model.Since is { } since ? Format(K.StatsChartSince, Day(since)) : this[K.KpiComputed],
        _ => Format(K.StatsChartDays, model.Days),
    };

    /// <summary>The day, or today the hour, that computed most; null while nothing has.</summary>
    public string? Busiest(StatisticsModel model) => model.Busiest is not { } bar ? null
        : model.Span == StatisticsSpan.Today
            ? Format(K.StatsBusiestHour, TimeOfDay(bar.Start), Length(bar.Total))
            : Format(K.StatsBusiestDay, Day(bar.Start), Length(bar.Total));

    /// <summary>"12.5 per active day"; today, on how many of the devices.</summary>
    public string JobsDetail(StatisticsModel model)
    {
        if (model.Jobs == 0) return this[K.KpiNoJobs];
        if (model.Span == StatisticsSpan.Today) return Format(K.StatsDevicesUsed, model.Devices.Count(d => d.Jobs > 0), model.Devices.Count);
        return Format(K.StatsPerActiveDay, ((double)model.Jobs / Math.Max(1, model.ActiveDays)).ToString("#,0.#", Culture));
    }

    /// <summary>"on 5 of 7 days"; "not used" without a job; nothing for a single day.</summary>
    public string UsageDetail(Usage usage, StatisticsModel model) =>
        usage.Jobs == 0 ? this[K.StatsUnused] : model.Days > 1 ? Format(K.StatsActiveDays, usage.ActiveDays, model.Days) : "";

    /// <summary>A date with the time of day in the user's format, e.g. "18.12.2026 14:32".</summary>
    public string DateAndTime(DateTimeOffset time) => TimeZoneInfo.ConvertTime(time, zone).ToString("g", Culture);

    /// <summary>The same for lists: without the year while it is the current one, e.g. "18.12. 14:32".</summary>
    public string DateAndTime(DateTimeOffset time, DateTimeOffset now)
    {
        var local = TimeZoneInfo.ConvertTime(time, zone);
        if (local.Year != TimeZoneInfo.ConvertTime(now, zone).Year) return DateAndTime(time);
        var day = Culture.DateTimeFormat.ShortDatePattern.Replace("y", "").Trim('/', '-', ' ').TrimStart('.', ' ');
        return local.ToString(day, Culture) + " " + local.ToString("t", Culture);
    }

    /// <summary>
    /// A version as people say it: "0.3.0", and between two versions with the commit that tells
    /// builds apart, "0.3.0 (1a2b3c4)". What is no version, such as a bare commit, stays as it is.
    /// </summary>
    public static string Version(string version)
    {
        var m = Described().Match(version);
        if (!m.Success) return version;
        var notes = new[] { m.Groups["commit"], m.Groups["dirty"] }.Where(g => g.Success).Select(g => g.Value).ToList();
        return m.Groups["number"].Value + (notes.Count > 0 ? " (" + string.Join(", ", notes) + ")" : "");
    }

    [GeneratedRegex(@"^v?(?<number>\d+\.\d+(\.\d+)?)(-\d+-g(?<commit>[0-9a-f]+))?(-(?<dirty>dirty))?$", RegexOptions.CultureInvariant)]
    private static partial Regex Described();

    /// <summary>"21 to 40 of 147"; "of more than 1,000" while the hub has rows that were not asked for yet.</summary>
    public string PageRange(int page, int size, int rows, bool more) =>
        Format(more ? K.PageRangeMore : K.PageRange, ((page - 1) * size + 1).ToString("N0", Culture),
            Math.Min(page * size, rows).ToString("N0", Culture), rows.ToString("N0", Culture));

    /// <summary>Under "No active jobs": the job that finished last, or how to start the first one.</summary>
    public string JobsNone(IReadOnlyList<Job> jobs, DateTimeOffset now) =>
        jobs.Where(j => j.State.IsTerminal() && j.Finished is not null).MaxBy(j => j.Finished) is { } last
            ? Format(K.JobsLast, JobName(last), Ago(last.Finished!.Value, now)) : this[K.JobsNoneYet];

    /// <summary>A line without the detail in brackets at its end, for a place too narrow for both.</summary>
    public static string Brief(string text) =>
        text.EndsWith(')') && text.LastIndexOf(" (", StringComparison.Ordinal) is > 0 and var at ? text[..at] : text;

    /// <summary>When a job ended: the time of day for today, with the date for an earlier day.</summary>
    public string FinishedAt(DateTimeOffset time, DateTimeOffset now) =>
        TimeZoneInfo.ConvertTime(time, zone).Date == TimeZoneInfo.ConvertTime(now, zone).Date ? TimeOfDay(time) : DateAndTime(time, now);

    public string QueuedJobDetail(Job job) =>
        job.Spec.Gpu ? Format(K.NeedsGpu, job.Spec.Project) : job.Spec.Project;

    /// <summary>How long the job has been waiting, e.g. "40 sec".</summary>
    public string? QueuedJobWait(Job job, DateTimeOffset now) =>
        job.Created is { } created ? Span(now - created) : null;

    public string? QueuedJobWaitLabel(Job job, DateTimeOffset now) =>
        QueuedJobWait(job, now) is { } wait ? Format(K.Waiting, wait) : null;

    /// <summary>The line under a list that was cut short, e.g. "3 more".</summary>
    public string MoreRows(int hidden) => hidden == 1 ? this[K.OneMore] : Format(K.More, hidden);

    private string WithMore(string first, int more) => more switch
    {
        <= 0 => first,
        1 => Format(K.AndOneMore, first),
        _ => Format(K.AndMore, first, more),
    };

    // MARK: Pause and wake

    public string? PauseHint(NetworkState s)
    {
        if (s.PauseRequest.Kind == ActionKind.Failed) return this[K.PauseRefused];
        if (s.Connection == ConnectionState.Connected && !s.HubReachable) return this[K.NeedsHub];
        // The header already says "Paused"; only the pending case needs a word here.
        if (s.Paused == PauseMode.AfterJob && s.ThisDevice is { Running.Count: > 0 }) return this[K.PausesAfterCurrentJob];
        return null;
    }

    public string WakeTitle(Device? target) =>
        target is null ? this[K.WakeTitle] : Format(K.WakeTitleDevice, target.Name);

    public string WakeHint(NetworkState s, Device? target, DateTimeOffset now)
    {
        if (s.WakeUnavailable) return this[K.WakeUnsupported];
        if (!s.HubReachable) return this[K.NeedsHub];
        if (target is null) return this[K.WakeNoTarget];
        if (target.Online) return Format(K.WakeAwake, target.Name);
        return s.WakeRequest.Kind switch
        {
            ActionKind.Sending => this[K.WakeSending],
            ActionKind.Failed => Format(K.WakeFailed, target.Name),
            ActionKind.Done when s.IsWaking(now) => Format(K.WakeWaking, target.Name),
            _ => Format(K.WakeAsleep, target.Name),
        };
    }

    // MARK: Settings

    /// <summary>"desktop-pc · agent 0.2.0 · cache 3.2 GB of 20 GB".</summary>
    public string AgentInfo(LocalStatus me)
    {
        var parts = new List<string> { me.Device };
        if (me.AgentVersion is { } version) parts.Add(Format(K.AgentVersion, Version(version)));
        if (me.CacheLimit > 0) parts.Add(Format(K.Cache, Bytes(me.CacheUsed), Bytes(me.CacheLimit)));
        return string.Join(Separator, parts.Where(p => p.Length > 0));
    }

    // MARK: Notifications

    public (string Title, string Body) Notification(Job job, DateTimeOffset now)
    {
        var name = JobTitle(job);
        var title = Format(job.State switch
        {
            JobState.Succeeded => K.NotifyFinished,
            JobState.TimedOut => K.NotifyTimedOut,
            JobState.Lost => K.NotifyLost,
            _ => K.NotifyFailed,
        }, name);

        var details = new List<string> { job.Spec.Project };
        if (job.Device is not null || job.Reused is not null) details.Add(Place(job));
        if (job.Elapsed(now) is { } elapsed) details.Add(Clock(elapsed));
        if (job.State == JobState.Failed && job.ExitCode is { } code) details.Add(Format(K.ExitCode, code));
        return (title, string.Join(Separator, details.Where(d => d.Length > 0)));
    }

    // MARK: Reasons

    /// <summary>
    /// The agent reports why a device takes no jobs in plain English ("gaming", "on battery",
    /// "GPU busy (85 %)", "train.py running"). Known ones are translated; others are shown as sent.
    /// </summary>
    public string Reason(string? reason)
    {
        var text = reason?.Trim() ?? "";
        switch (text)
        {
            case "gaming": return this[K.ReasonGaming];
            case "on battery": return this[K.ReasonOnBattery];
        }
        if (GpuBusy().Match(text) is { Success: true } gpu)
            return Format(K.ReasonGpuBusy, int.Parse(gpu.Groups[1].Value, CultureInfo.InvariantCulture));
        if (ProgramRunning().Match(text) is { Success: true } program)
            return Format(K.ReasonProgramRunning, program.Groups[1].Value);
        return text.Length == 0 ? text : char.ToUpper(text[0], Culture) + text[1..];
    }

    /// <summary>
    /// A reason the hub sent as a code, in the app's language. A code this version does not
    /// know shows the hub's text instead, as <see cref="Reason(string?)"/> would.
    /// </summary>
    public string Reason(Models.Reason? reason, string? fallback)
    {
        if (reason is null) return Reason(fallback);
        string? Arg(string name) => reason.Arg(name);
        string? text = reason.Code switch
        {
            "other" => Reason(Arg("text") ?? fallback),
            "process" or "gpu_busy" or "cpu_busy" or "runtime_down" => Named("Code_" + reason.Code, reason.Args),
            "disk_low" => Named(K.CodeDiskLow, new Dictionary<string, string>
            {
                ["free"] = HumanBytes(Arg("free")),
                ["need"] = HumanBytes(Arg("need")),
            }),
            "runs_here" or "runs_elsewhere" => Named(Arg("runs") == "1" ? $"Code_{reason.Code}_one" : "Code_" + reason.Code, reason.Args),
            "no_history" => Named(K.CodeNoHistory, reason.Args),
            _ => strings.Get("Code_" + reason.Code) is var plain && plain != "Code_" + reason.Code ? plain : null,
        };
        if (text is null) return Reason(fallback ?? reason.Code);
        if (reason.Code is "runs_here" or "runs_elsewhere" or "no_history" && Arg("busy_percent") is { } busy)
            text = Named(K.CodeBusyPercent, new Dictionary<string, string> { ["text"] = text, ["percent"] = busy });
        return text;
    }

    /// <summary>Fills <c>{name}</c> placeholders; an argument the text does not use is ignored.</summary>
    private string Named(string key, IReadOnlyDictionary<string, string> args) =>
        NamedPlaceholder().Replace(strings.Get(key), m => args.TryGetValue(m.Groups[1].Value, out var v) ? v : m.Value);

    [GeneratedRegex(@"\{([a-z_]+)\}", RegexOptions.CultureInvariant)]
    private static partial Regex NamedPlaceholder();

    /// <summary>A size the hub wrote as "4.0 GiB" in this app's units and number format; unreadable sizes stay as sent.</summary>
    private string HumanBytes(string? text)
    {
        if (text is null) return "";
        var m = HubBytes().Match(text);
        if (!m.Success) return text;
        var value = double.Parse(m.Groups[1].Value, CultureInfo.InvariantCulture);
        var scale = m.Groups[2].Value switch { "GiB" => 1L << 30, "MiB" => 1L << 20, _ => 1L };
        return Bytes((long)(value * scale));
    }

    [GeneratedRegex(@"^(\d+(?:\.\d+)?) (GiB|MiB|B)$", RegexOptions.CultureInvariant)]
    private static partial Regex HubBytes();

    [GeneratedRegex(@"^GPU busy \((\d{1,3}) ?%\)$", RegexOptions.CultureInvariant)]
    private static partial Regex GpuBusy();

    [GeneratedRegex(@"^(.+) running$", RegexOptions.CultureInvariant)]
    private static partial Regex ProgramRunning();

    // MARK: Numbers, durations and times

    /// <summary>A running clock: "4:12" or "1:04:12".</summary>
    public static string Clock(TimeSpan duration)
    {
        var total = (long)Math.Max(0, Math.Floor(duration.TotalSeconds));
        var (h, m, s) = (total / 3600, total / 60 % 60, total % 60);
        return h > 0
            ? string.Create(CultureInfo.InvariantCulture, $"{h}:{m:00}:{s:00}")
            : string.Create(CultureInfo.InvariantCulture, $"{m}:{s:00}");
    }

    /// <summary>A length such as a time limit: "45 sec", "30 min", "2 hr" or "1 hr 30 min".</summary>
    public string Length(TimeSpan duration)
    {
        if (duration.TotalSeconds < 60) return Format(K.DurationSeconds, (int)Math.Max(0, Math.Floor(duration.TotalSeconds)));
        return Minutes((long)Math.Round(duration.TotalMinutes, MidpointRounding.AwayFromZero));
    }

    /// <summary>An estimate in whole minutes, rounded up and at least 1: "1 min", "18 min", "2 hr", "1 hr 20 min".</summary>
    public string MinutesUp(TimeSpan duration) => Minutes(WholeMinutesUp(duration));

    private static long WholeMinutesUp(TimeSpan duration) => Math.Max(1, (long)Math.Ceiling(duration.TotalMinutes));

    private string Minutes(long minutes)
    {
        var (h, m) = (minutes / 60, minutes % 60);
        if (h == 0) return Format(K.DurationMinutes, m);
        return m == 0 ? Format(K.DurationHours, h) : Format(K.DurationHoursMinutes, h, m);
    }

    /// <summary>A short, rough span in its largest unit: "45 sec", "2 min", "3 hr".</summary>
    public string Span(TimeSpan duration)
    {
        if (duration < TimeSpan.Zero) duration = TimeSpan.Zero;
        if (duration.TotalSeconds < 60) return Format(K.DurationSeconds, (int)duration.TotalSeconds);
        if (duration.TotalMinutes < 60) return Format(K.DurationMinutes, (int)duration.TotalMinutes);
        return Format(K.DurationHours, (long)duration.TotalHours);
    }

    /// <summary>"just now", "5 min ago", "2 hr ago", "yesterday", "3 days ago".</summary>
    public string Ago(DateTimeOffset then, DateTimeOffset now)
    {
        var span = now - then;
        if (span.TotalMinutes < 1) return this[K.AgoJustNow];
        if (span.TotalHours < 1) return Format(K.AgoMinutes, (int)span.TotalMinutes);
        if (span.TotalDays < 1) return Format(K.AgoHours, (int)span.TotalHours);
        if (span.TotalDays < 2) return this[K.AgoYesterday];
        return Format(K.AgoDays, (int)span.TotalDays);
    }

    public string Percent(double value) =>
        Format(K.Percent, (int)Math.Round(Math.Clamp(value, 0, 999), MidpointRounding.AwayFromZero));

    /// <summary>Binary sizes in the units Windows Explorer uses: "512 MB", "3.2 GB".</summary>
    public string Bytes(long count)
    {
        string[] units = ["B", "KB", "MB", "GB", "TB"];
        double value = Math.Max(0, count);
        var unit = 0;
        while (value >= 1024 && unit < units.Length - 1)
        {
            value /= 1024;
            unit++;
        }
        var number = unit == 0 || value >= 10 ? value.ToString("0", Culture) : value.ToString("0.#", Culture);
        return number + " " + units[unit];
    }

    /// <summary>The local time of day in the user's format, e.g. "14:32" or "2:32 PM".</summary>
    public string TimeOfDay(DateTimeOffset time) => TimeZoneInfo.ConvertTime(time, zone).ToString("t", Culture);
}
