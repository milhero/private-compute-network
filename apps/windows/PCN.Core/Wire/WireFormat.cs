using System.Text;
using System.Text.Json;
using PCN.Core.Models;

namespace PCN.Core.Wire;

/// <summary>
/// Decodes the JSON of the local API (see docs/api.md, "Local API (desktop apps)", and api/types.go).
/// Element readers return null for an element that cannot be used (a device without a name, a job
/// without an ID); document readers throw <see cref="FormatException"/> when the whole answer is unusable.
/// </summary>
public static class WireFormat
{
    private static readonly JsonDocumentOptions Options = new() { MaxDepth = 64 };

    // MARK: Documents

    public static LocalStatus ParseLocalStatus(ReadOnlyMemory<byte> utf8)
    {
        using var doc = Open(utf8);
        if (doc.RootElement.ValueKind != JsonValueKind.Object) throw new FormatException("The status is not a JSON object.");
        return ReadLocalStatus(doc.RootElement);
    }

    /// <summary>Reads <c>[]Device</c>. Go encodes an empty list as null, which is read as empty.</summary>
    public static IReadOnlyList<Device> ParseDevices(ReadOnlyMemory<byte> utf8) => ParseList(utf8, ReadDevice);

    /// <summary>Reads <c>[]Job</c>. Go encodes an empty list as null, which is read as empty.</summary>
    public static IReadOnlyList<Job> ParseJobs(ReadOnlyMemory<byte> utf8) => ParseList(utf8, ReadJob);

    public static Stats ParseStats(ReadOnlyMemory<byte> utf8)
    {
        using var doc = Open(utf8);
        var e = doc.RootElement;
        if (e.ValueKind != JsonValueKind.Object) throw new FormatException("The statistics are not a JSON object.");
        return new Stats
        {
            From = e.Time("from"),
            To = e.Time("to"),
            Bucket = e.String("bucket") == "hour" ? StatsBucket.Hour : StatsBucket.Day,
            Group = e.String("group") == "project" ? StatsGroup.Project : StatsGroup.Device,
            Buckets = e.List("buckets", b => b.Time("start") is { } start ? new StatsSlice(start, b.List("rows", ReadStatsRow)) : null),
            Totals = e.List("totals", ReadStatsRow),
            Saved = e.TryField("saved", out var s) && s.ValueKind == JsonValueKind.Object
                ? new SavedTime(s.String("baseline_tag") ?? "", s.Int("jobs"), s.Duration("time") ?? TimeSpan.Zero)
                : null,
        };
    }

    private static StatsRow? ReadStatsRow(JsonElement e) => e.NonEmptyString("key") is { } key
        ? new StatsRow
        {
            Key = key,
            Jobs = e.Int("jobs"),
            Succeeded = e.Int("succeeded"),
            Failed = e.Int("failed"),
            Cancelled = e.Int("cancelled"),
            Compute = e.Duration("compute") ?? TimeSpan.Zero,
            MedianRun = e.Duration("median_run") ?? TimeSpan.Zero,
        }
        : null;

    public static DeviceMeasurements ParseMeasurements(ReadOnlyMemory<byte> utf8)
    {
        using var doc = Open(utf8);
        var e = doc.RootElement;
        if (e.ValueKind != JsonValueKind.Object) throw new FormatException("The measurements are not a JSON object.");
        return new DeviceMeasurements
        {
            Points = e.List("points", p => p.Time("at") is { } at ? new MeasurePoint(at, ReadMeasures(p)) : null),
            Slowdown = e.Double("slowdown"),
            Influences = e.List("influences", i => i.NonEmptyString("sensor") is { } sensor
                ? new Influence(sensor, i.Double("effect"), i.Double("mean"), i.Double("spread")) : null),
            Runs = e.Int("runs"),
        };
    }

    /// <summary>Each value as the hub writes it: <c>[samples, mean, highest]</c>.</summary>
    private static Dictionary<string, Measure> ReadMeasures(JsonElement point)
    {
        var values = new Dictionary<string, Measure>();
        if (!point.TryField("values", out var all) || all.ValueKind != JsonValueKind.Object) return values;
        foreach (var value in all.EnumerateObject())
        {
            if (value.Value.ValueKind != JsonValueKind.Array || value.Value.GetArrayLength() < 2) continue;
            var (samples, mean) = (value.Value[0], value.Value[1]);
            if (samples.ValueKind == JsonValueKind.Number && mean.ValueKind == JsonValueKind.Number && samples.GetDouble() >= 1)
                values[value.Name] = new Measure((int)samples.GetDouble(), mean.GetDouble());
        }
        return values;
    }

    public static LocalSettings ParseLocalSettings(ReadOnlyMemory<byte> utf8)
    {
        using var doc = Open(utf8);
        var e = doc.RootElement;
        if (e.ValueKind != JsonValueKind.Object) throw new FormatException("The settings are not a JSON object.");
        var limits = e.TryField("limits", out var l) ? l : default;
        var hardware = e.TryField("hardware", out var h) ? h : default;
        return new LocalSettings
        {
            WhileActive = WhileActiveModes.Parse(e.String("while_active")) ?? WhileActive.Full,
            Modes = e.StringList("modes").Select(WhileActiveModes.Parse).OfType<WhileActive>().ToList(),
            Limits = new LocalLimits { Cpus = limits.Double("cpus"), Memory = limits.Size("memory"), Gpu = limits.Bool("gpu") },
            CacheLimit = e.Size("cache_limit"),
            Hardware = new LocalHardware
            {
                Cpus = hardware.Int("cpus"),
                Memory = hardware.Size("memory"),
                HostMemory = hardware.Size("host_memory"),
                Gpu = hardware.Bool("gpu"),
                DiskFree = hardware.Size("disk_free"),
                CacheUsed = hardware.Size("cache_used"),
            },
        };
    }

    /// <summary>Reads <c>{"freed": bytes}</c>, the answer to clearing the cache.</summary>
    public static long ParseFreed(ReadOnlyMemory<byte> utf8)
    {
        using var doc = Open(utf8);
        return doc.RootElement.ValueKind == JsonValueKind.Object ? doc.RootElement.Size("freed") : 0;
    }

    public static Invitation ParseInvitation(ReadOnlyMemory<byte> utf8)
    {
        using var doc = Open(utf8);
        var e = doc.RootElement;
        // Without an ID the invitation could be neither confirmed nor withdrawn.
        if (e.ValueKind != JsonValueKind.Object || e.String("id") is not { Length: > 0 } id)
            throw new FormatException("The invitation has no ID.");
        return new Invitation
        {
            Id = id,
            State = e.String("state") switch
            {
                "answered" => InvitationState.Answered,
                "confirmed" => InvitationState.Confirmed,
                "refused" => InvitationState.Refused,
                _ => InvitationState.Open,
            },
            Code = e.String("code") is { Length: > 0 } code ? code : null,
            Device = e.String("device") ?? "",
            System = e.String("system") ?? "",
            Replaces = e.Bool("replaces"),
            TriesLeft = e.Int("tries_left"),
            Expires = e.Time("expires"),
        };
    }

    /// <summary>Reads a single device, as the pause and wake routes return it; null when it cannot be read.</summary>
    public static Device? TryParseDevice(ReadOnlyMemory<byte> utf8)
    {
        try
        {
            using var doc = JsonDocument.Parse(utf8, Options);
            return ReadDevice(doc.RootElement);
        }
        catch (JsonException)
        {
            return null;
        }
    }

    /// <summary>
    /// Reads the data of one server-sent event. The type comes from the JSON, or from the SSE
    /// <c>event:</c> field when the JSON has none. Returns null for anything that is not an event.
    /// </summary>
    public static HubEvent? TryParseEvent(string data, string? sseEvent = null)
    {
        try
        {
            using var doc = JsonDocument.Parse(Encoding.UTF8.GetBytes(data), Options);
            var e = doc.RootElement;
            if (e.ValueKind != JsonValueKind.Object) return null;
            var type = e.NonEmptyString("type") ?? (sseEvent is { Length: > 0 } and not "message" ? sseEvent : "");
            return new HubEvent
            {
                Type = type,
                At = e.Time("at"),
                Device = e.TryField("device", out var d) ? ReadDevice(d) : null,
                Job = e.TryField("job", out var j) ? ReadJob(j) : null,
            };
        }
        catch (JsonException)
        {
            return null;
        }
    }

    /// <summary>Reads the error body of a non-2xx answer; null when it is not an <c>APIError</c>.</summary>
    public static ApiError? TryParseApiError(ReadOnlyMemory<byte> utf8)
    {
        if (utf8.IsEmpty) return null;
        try
        {
            using var doc = JsonDocument.Parse(utf8, Options);
            var e = doc.RootElement;
            if (e.NonEmptyString("code") is not { } code) return null;
            var fields = new Dictionary<string, string>();
            if (e.TryField("fields", out var f) && f.ValueKind == JsonValueKind.Object)
            {
                foreach (var field in f.EnumerateObject())
                    if (field.Value.ValueKind == JsonValueKind.String) fields[field.Name] = field.Value.GetString()!;
            }
            return new ApiError(code, e.String("message") ?? "") { Fields = fields, Reason = ReadReason(e, "reason") };
        }
        catch (JsonException)
        {
            return null;
        }
    }

    private static JsonDocument Open(ReadOnlyMemory<byte> utf8)
    {
        try
        {
            return JsonDocument.Parse(utf8, Options);
        }
        catch (JsonException e)
        {
            throw new FormatException("The answer is not valid JSON.", e);
        }
    }

    private static IReadOnlyList<T> ParseList<T>(ReadOnlyMemory<byte> utf8, Func<JsonElement, T?> read) where T : class
    {
        using var doc = Open(utf8);
        return doc.RootElement.ValueKind switch
        {
            JsonValueKind.Null => [],
            JsonValueKind.Array => doc.RootElement.List(read),
            _ => throw new FormatException("The answer is not a JSON list."),
        };
    }

    // MARK: Elements

    public static Device? ReadDevice(JsonElement e)
    {
        // A device without a name cannot be shown or addressed.
        if (e.NonEmptyString("name") is not { } name) return null;
        var limits = e.TryField("limits", out var l) ? l : default;
        var load = e.TryField("load", out var d) ? d : default;
        return new Device
        {
            Name = name,
            Roles = e.StringList("roles"),
            Tags = e.StringList("tags"),
            Projects = e.StringList("projects"),
            Os = e.String("os") ?? "",
            Arch = e.String("arch") ?? "",
            Online = e.Bool("online"),
            Paused = PauseModes.Parse(e.String("paused")),
            Blocked = e.NonEmptyString("blocked"),
            BlockedReason = ReadReason(e, "blocked_reason"),
            Extension = e.TryField("extension", out var x) && x.Time("until") is { } until
                ? new Extension(until, x.NonEmptyString("by"), PauseModes.Parse(x.String("then")))
                : null,
            BusyUntil = e.Time("busy_until"),
            Limits = new DeviceLimits
            {
                MaxJobs = limits.Int("max_jobs"),
                Cpus = limits.Double("cpus"),
                Memory = limits.Size("memory"),
                Gpu = limits.Bool("gpu"),
            },
            Load = new DeviceLoad
            {
                CpuPercent = load.Double("cpu_percent"),
                GpuPercent = ReadSensor(load, "gpu_percent"),
                CpuTemperature = ReadSensor(load, "cpu_temp"),
                GpuTemperature = ReadSensor(load, "gpu_temp"),
                GpuWatts = ReadSensor(load, "gpu_watts"),
                Cores = load.Int("cores"),
                HostMemFree = load.Size("host_mem_free"),
                HostMemTotal = load.Size("host_mem_total"),
                MemFree = load.Size("mem_free"),
                MemTotal = load.Size("mem_total"),
                DiskFree = load.Size("disk_free"),
                CacheUsed = load.Size("cache_used"),
                Jobs = ReadUsage(load),
            },
            Running = e.StringList("running"),
            Version = e.NonEmptyString("version"),
            LastSeen = e.Time("last_seen"),
            // Only a present, non-null "wake" object means the hub can wake the device.
            Wakeable = e.TryField("wake", out var wake) && wake.ValueKind == JsonValueKind.Object,
            AutoWake = wake.ValueKind == JsonValueKind.Object && wake.Bool("auto"),
        };
    }

    /// <summary>A measured value; null when the device cannot tell, which is not the same as zero.</summary>
    private static double? ReadSensor(JsonElement load, string name) =>
        load.TryField("sensors", out var sensors) && sensors.TryField(name, out var value) && value.ValueKind == JsonValueKind.Number ? value.GetDouble() : null;

    private static Dictionary<string, JobUsage> ReadUsage(JsonElement load)
    {
        var usage = new Dictionary<string, JobUsage>();
        if (!load.TryField("jobs", out var jobs) || jobs.ValueKind != JsonValueKind.Object) return usage;
        foreach (var job in jobs.EnumerateObject())
        {
            if (job.Value.ValueKind != JsonValueKind.Object) continue;
            usage[job.Name] = new JobUsage
            {
                Cpus = job.Value.Double("cpus"),
                Memory = job.Value.Size("memory"),
                CpuLimit = job.Value.Double("cpu_limit"),
                MemoryLimit = job.Value.Size("memory_limit"),
            };
        }
        return usage;
    }

    public static Job? ReadJob(JsonElement e)
    {
        // Without an ID a job cannot be tracked across updates.
        if (e.NonEmptyString("id") is not { } id) return null;
        return new Job
        {
            Id = id,
            Spec = e.TryField("spec", out var spec) ? ReadSpec(spec) : JobSpec.Empty,
            State = JobStates.Parse(e.String("state")),
            Device = e.NonEmptyString("device"),
            Attempt = e.Int("attempt"),
            SubmittedBy = e.NonEmptyString("submitted_by"),
            Commit = e.NonEmptyString("commit"),
            Dirty = e.Bool("dirty"),
            ExitCode = e.OptionalInt("exit_code"),
            Error = e.NonEmptyString("error"),
            Local = e.Bool("local"),
            Reused = e.NonEmptyString("reused"),
            Forecast = e.Duration("forecast"),
            Waiting = e.NonEmptyString("waiting"),
            WaitingReason = ReadReason(e, "waiting_reason"),
            WaitingDevice = e.NonEmptyString("waiting_device"),
            Ends = e.Time("ends"),
            EndsLate = e.Time("ends_late"),
            Needs = e.TryField("uses", out var u) && u.ValueKind == JsonValueKind.Object
                ? new JobNeeds(u.Double("cpus"), u.Size("memory"), u.Double("asks_cpus"), u.Size("asks_memory"))
                : null,
            Placement = e.TryField("placement", out var p) && p.ValueKind == JsonValueKind.Object
                ? new Placement { Device = p.NonEmptyString("device"), Force = p.Bool("force"), First = p.Bool("first"), By = p.NonEmptyString("by") }
                : null,
            RunTime = e.TryField("timings", out var t) && t.ValueKind == JsonValueKind.Object ? t.Duration("run") : null,
            Estimates = e.List("estimates", ReadEstimate),
            Comparison = e.List("comparison", ReadEstimate),
            Created = e.Time("created"),
            Started = e.Time("started"),
            Finished = e.Time("finished"),
        };
    }

    private static JobSpec ReadSpec(JsonElement e)
    {
        var resources = e.TryField("resources", out var r) ? r : default;
        return new JobSpec
        {
            Project = e.String("project") ?? "",
            Name = e.String("name") ?? "",
            Kind = e.String("kind") ?? "",
            Toolbox = e.String("toolbox") ?? "",
            Timeout = e.Duration("timeout"),
            Cpus = resources.Double("cpus"),
            Memory = resources.Size("memory"),
            Gpu = resources.Bool("gpu"),
            Shards = e.Int("shards"),
            Shard = e.Int("shard"),
        };
    }

    private static DeviceEstimate? ReadEstimate(JsonElement e)
    {
        // An estimate that names no device says nothing the app can show.
        if (e.NonEmptyString("device") is not { } device) return null;
        return new DeviceEstimate
        {
            Device = device,
            Eligible = e.Bool("eligible"),
            Reason = e.NonEmptyString("reason"),
            ReasonCode = ReadReason(e, "reason_code"),
            CanForce = e.Bool("can_force"),
            Basis = e.NonEmptyString("basis"),
            BasisCode = ReadReason(e, "basis_code"),
            Run = e.Duration("run"),
            Usual = e.Duration("usual"),
            Factors = e.List("factors", ReadFactor),
            Cpus = e.Double("cpus"),
            Memory = e.Size("memory"),
            Busy = e.Bool("busy"),
            Wait = e.Duration("wait"),
            Wake = e.Duration("wake"),
            Finish = e.Duration("finish"),
        };
    }

    /// <summary>Reads a <c>{code, args}</c> field; null when it is missing or has no code.</summary>
    private static Reason? ReadReason(JsonElement obj, string name)
    {
        if (!obj.TryField(name, out var r) || r.ValueKind != JsonValueKind.Object || r.NonEmptyString("code") is not { } code) return null;
        return new Reason(code, ReadArgs(r));
    }

    private static Dictionary<string, string> ReadArgs(JsonElement e)
    {
        var args = new Dictionary<string, string>();
        if (e.TryField("args", out var a) && a.ValueKind == JsonValueKind.Object)
        {
            foreach (var arg in a.EnumerateObject())
                if (arg.Value.ValueKind == JsonValueKind.String) args[arg.Name] = arg.Value.GetString()!;
        }
        return args;
    }

    private static RunFactor? ReadFactor(JsonElement e) =>
        e.NonEmptyString("code") is { } code && e.SignedDuration("extra") is { } extra ? new RunFactor(code, ReadArgs(e), extra) : null;

    public static LocalStatus ReadLocalStatus(JsonElement e) => new()
    {
        Device = e.String("device") ?? "",
        AgentVersion = e.NonEmptyString("agent_version"),
        Hub = e.NonEmptyString("hub"),
        HubReachable = e.Bool("hub_reachable"),
        ConnectedSince = e.Time("connected_since"),
        Paused = PauseModes.Parse(e.String("paused")),
        Blocked = e.NonEmptyString("blocked"),
        BlockedReason = ReadReason(e, "blocked_reason"),
        Power = e.String("power") switch
        {
            "ac" => PowerSource.Ac,
            "battery" => PowerSource.Battery,
            _ => PowerSource.Unknown,
        },
        Running = e.List("running", ReadJob),
        CacheUsed = e.Size("cache_used"),
        CacheLimit = e.Size("cache_limit"),
    };
}
