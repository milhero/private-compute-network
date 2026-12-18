namespace PCN.Core.Display;

/// <summary>
/// Every resource key the app looks up. The .resw files in PCN.Tray/Strings hold the English and
/// German strings; a test checks that both have exactly these keys with matching placeholders.
/// </summary>
public static class TextKeys
{
    public const string AppName = "AppName";
    public const string ToolTip = "ToolTip";

    // Header titles
    public const string HeaderConnecting = "Header_Connecting";
    public const string HeaderNoAgent = "Header_NoAgent";
    public const string HeaderAgentNotRunning = "Header_AgentNotRunning";
    public const string HeaderAccessDenied = "Header_AccessDenied";
    public const string HeaderAgentError = "Header_AgentError";
    public const string HeaderReady = "Header_Ready";
    public const string HeaderComputing = "Header_Computing";
    public const string HeaderPaused = "Header_Paused";
    public const string HeaderBlocked = "Header_Blocked";
    public const string HeaderHubUnreachable = "Header_HubUnreachable";

    // Header subtitles
    public const string SubtitleConnecting = "Subtitle_Connecting";
    public const string SubtitleNoAgent = "Subtitle_NoAgent";
    public const string SubtitleAgentNotRunning = "Subtitle_AgentNotRunning";
    public const string SubtitleAccessDenied = "Subtitle_AccessDenied";
    public const string SubtitleAgentError = "Subtitle_AgentError";
    public const string SubtitleReady = "Subtitle_Ready";
    public const string SubtitleComputing = "Subtitle_Computing";
    public const string SubtitlePausesAfter = "Subtitle_PausesAfter";
    public const string SubtitlePaused = "Subtitle_Paused";
    public const string SubtitleLastKnown = "Subtitle_LastKnown";
    public const string SubtitleJobsContinue = "Subtitle_JobsContinue";
    public const string AndOneMore = "AndOneMore";
    public const string AndMore = "AndMore";

    // Devices
    public const string Devices = "Devices";
    public const string DevicesOnline = "DevicesOnline";
    public const string NoDevices = "NoDevices";
    public const string ThisPc = "ThisPc";
    public const string DeviceComputing = "Device_Computing";
    public const string DevicePaused = "Device_Paused";
    public const string DeviceReady = "Device_Ready";
    public const string DeviceOffline = "Device_Offline";
    public const string DeviceOfflineSince = "Device_OfflineSince";
    public const string Cpu = "Cpu";

    // Jobs
    public const string Jobs = "Jobs";
    public const string NothingRunning = "NothingRunning";
    public const string Running = "Running";
    public const string Queue = "Queue";
    public const string Preparing = "Preparing";
    public const string JobOnDevice = "JobOnDevice";
    public const string Limit = "Limit";
    public const string AboutLeft = "AboutLeft";
    public const string LongerThanExpected = "LongerThanExpected";
    public const string EstimateWaits = "Estimate_Waits";
    public const string EstimateWakesUp = "Estimate_WakesUp";
    public const string EstimateNotOn = "Estimate_NotOn";
    public const string EstimateElsewhere = "Estimate_Elsewhere";
    public const string NeedsGpu = "NeedsGpu";
    public const string Waiting = "Waiting";
    public const string OneMore = "OneMore";
    public const string More = "More";

    // Pause and wake
    public const string PauseThisPc = "PauseThisPc";
    public const string When = "When";
    public const string PauseNow = "PauseNow";
    public const string PauseAfterJob = "PauseAfterJob";
    public const string PauseRefused = "PauseRefused";
    public const string NeedsHub = "NeedsHub";
    public const string PausesAfterCurrentJob = "PausesAfterCurrentJob";
    public const string WakeTitle = "Wake_Title";
    public const string WakeTitleDevice = "Wake_TitleDevice";
    public const string WakeUnsupported = "Wake_Unsupported";
    public const string WakeNoTarget = "Wake_NoTarget";
    public const string WakeAwake = "Wake_Awake";
    public const string WakeSending = "Wake_Sending";
    public const string WakeFailed = "Wake_Failed";
    public const string WakeWaking = "Wake_Waking";
    public const string WakeAsleep = "Wake_Asleep";

    // Settings and footer
    public const string Settings = "Settings";
    public const string Quit = "Quit";
    public const string Open = "Open";
    public const string Notifications = "Notifications";
    public const string NotificationsDetail = "Notifications_Detail";
    public const string NotificationsOff = "Notifications_Off";
    public const string NotificationsUnavailable = "Notifications_Unavailable";
    public const string OpenAtSignIn = "OpenAtSignIn";
    public const string OpenAtSignInDetail = "OpenAtSignIn_Detail";
    public const string DeviceToWake = "DeviceToWake";
    public const string AgentVersion = "AgentVersion";
    public const string Cache = "Cache";

    // Notifications
    public const string NotifyFinished = "Notify_Finished";
    public const string NotifyFailed = "Notify_Failed";
    public const string NotifyTimedOut = "Notify_TimedOut";
    public const string NotifyLost = "Notify_Lost";
    public const string ExitCode = "ExitCode";

    // Reasons the agent reports in plain English
    public const string ReasonGaming = "Reason_Gaming";
    public const string ReasonOnBattery = "Reason_OnBattery";
    public const string ReasonGpuBusy = "Reason_GpuBusy";
    public const string ReasonProgramRunning = "Reason_ProgramRunning";

    // Units
    public const string Percent = "Percent";
    public const string DurationSeconds = "Duration_Seconds";
    public const string DurationMinutes = "Duration_Minutes";
    public const string DurationHours = "Duration_Hours";
    public const string DurationHoursMinutes = "Duration_HoursMinutes";
    public const string AgoJustNow = "Ago_JustNow";
    public const string AgoMinutes = "Ago_Minutes";
    public const string AgoHours = "Ago_Hours";
    public const string AgoYesterday = "Ago_Yesterday";
    public const string AgoDays = "Ago_Days";

    // Reason codes (see docs/api.md, "Reason codes"); placeholders have names.
    public const string CodeGaming = "Code_gaming";
    public const string CodeProcess = "Code_process";
    public const string CodeGpuBusy = "Code_gpu_busy";
    public const string CodeDiskLow = "Code_disk_low";
    public const string CodeRuntimeDown = "Code_runtime_down";
    public const string CodeInUse = "Code_in_use";
    public const string CodePinnedElsewhere = "Code_pinned_elsewhere";
    public const string CodeWrongProject = "Code_wrong_project";
    public const string CodeAvoided = "Code_avoided";
    public const string CodeOffline = "Code_offline";
    public const string CodePaused = "Code_paused";
    public const string CodeShuttingDown = "Code_shutting_down";
    public const string CodeArch = "Code_arch";
    public const string CodeVpsOnly = "Code_vps_only";
    public const string CodeAwayFromHome = "Code_away_from_home";
    public const string CodeNotIsolated = "Code_not_isolated";
    public const string CodeNoGpu = "Code_no_gpu";
    public const string CodeBusy = "Code_busy";
    public const string CodeTooFewCpus = "Code_too_few_cpus";
    public const string CodeTooLittleMemory = "Code_too_little_memory";
    public const string CodeNoDevice = "Code_no_device";
    public const string CodeRunsHereOne = "Code_runs_here_one";
    public const string CodeRunsHere = "Code_runs_here";
    public const string CodeRunsElsewhereOne = "Code_runs_elsewhere_one";
    public const string CodeRunsElsewhere = "Code_runs_elsewhere";
    public const string CodeNoHistory = "Code_no_history";
    public const string CodeBusyPercent = "Code_busy_percent";
    public const string StateUnknown = "State_Unknown";
    public const string StateQueued = "State_Queued";
    public const string StateAssigned = "State_Assigned";
    public const string StateRunning = "State_Running";
    public const string StateSucceeded = "State_Succeeded";
    public const string StateFailed = "State_Failed";
    public const string StateCancelled = "State_Cancelled";
    public const string StateTimedOut = "State_TimedOut";
    public const string StateLost = "State_Lost";
    public const string DeltaToday = "Delta_Today";
    public const string DeltaWeek = "Delta_Week";
    public const string DeltaMonth = "Delta_Month";
    public const string NavOverview = "Nav_Overview";
    public const string NavHistory = "Nav_History";
    public const string NavProjects = "Nav_Projects";
    public const string DeviceNotSetUp = "Device_NotSetUp";
    public const string FooterConnected = "Footer_Connected";
    public const string PeriodToday = "Period_Today";
    public const string PeriodWeek = "Period_Week";
    public const string PeriodMonth = "Period_Month";
    public const string KpiJobsToday = "Kpi_JobsToday";
    public const string KpiJobsWeek = "Kpi_JobsWeek";
    public const string KpiJobsMonth = "Kpi_JobsMonth";
    public const string KpiComputed = "Kpi_Computed";
    public const string KpiSucceeded = "Kpi_Succeeded";
    public const string KpiSucceededOf = "Kpi_SucceededOf";
    public const string KpiFailed = "Kpi_Failed";
    public const string KpiNoneFailed = "Kpi_NoneFailed";
    public const string KpiFaster = "Kpi_Faster";
    public const string KpiFasterDetail = "Kpi_FasterDetail";
    public const string KpiNoJobs = "Kpi_NoJobs";
    public const string RunningNow = "RunningNow";
    public const string ForProject = "ForProject";
    public const string RunningNothing = "RunningNothing";
    public const string QueueEmpty = "QueueEmpty";
    public const string Next = "Next";
    public const string LiveLog = "LiveLog";
    public const string Log = "Log";
    public const string CancelJob = "CancelJob";
    public const string CancelJobTitle = "CancelJob_Title";
    public const string CancelJobBody = "CancelJob_Body";
    public const string CancelJobConfirm = "CancelJob_Confirm";
    public const string CancelJobKeep = "CancelJob_Keep";
    public const string CancelJobFailed = "CancelJob_Failed";
    public const string ChartToday = "Chart_Today";
    public const string ChartWeek = "Chart_Week";
    public const string ChartMonth = "Chart_Month";
    public const string TimelineToday = "Timeline_Today";
    public const string TimelineDay = "Timeline_Day";
    public const string TimelineHint = "Timeline_Hint";
    public const string Recent = "Recent";
    public const string RecentNone = "RecentNone";
    public const string LoadFailed = "LoadFailed";
    public const string Retry = "Retry";
    public const string WaitingForDevice = "WaitingForDevice";
    public const string ColumnJob = "Column_Job";
    public const string ColumnProject = "Column_Project";
    public const string ColumnDevice = "Column_Device";
    public const string ColumnStart = "Column_Start";
    public const string ColumnDuration = "Column_Duration";
    public const string ColumnStatus = "Column_Status";
    public const string FilterAllProjects = "Filter_AllProjects";
    public const string FilterAllDevices = "Filter_AllDevices";
    public const string FilterAllStates = "Filter_AllStates";
    public const string RangeToday = "Range_Today";
    public const string RangeWeek = "Range_Week";
    public const string RangeMonth = "Range_Month";
    public const string RangeAll = "Range_All";
    public const string HistoryEmpty = "HistoryEmpty";
    public const string LoadMore = "LoadMore";
    public const string ProjectsEmpty = "ProjectsEmpty";
    public const string ProjectsPeriod = "Projects_Period";
    public const string ProjectsSuccess = "Projects_Success";
    public const string ProjectsMedian = "Projects_Median";
    public const string ProjectsFastest = "Projects_Fastest";
    public const string ProjectsLastRuns = "Projects_LastRuns";
    public const string LogTitle = "Log_Title";
    public const string LogEmpty = "Log_Empty";
    public const string LogClose = "Log_Close";
    public const string LogLive = "Log_Live";
    public const string ResumeThisPc = "ResumeThisPc";
    public const string PauseDevice = "PauseDevice";
    public const string ResumeDevice = "ResumeDevice";
}
