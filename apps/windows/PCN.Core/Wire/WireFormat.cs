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
            return e.NonEmptyString("code") is { } code ? new ApiError(code, e.String("message") ?? "") : null;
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
            Os = e.String("os") ?? "",
            Arch = e.String("arch") ?? "",
            Online = e.Bool("online"),
            Paused = PauseModes.Parse(e.String("paused")),
            Blocked = e.NonEmptyString("blocked"),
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
                MemFree = load.Size("mem_free"),
                MemTotal = load.Size("mem_total"),
                DiskFree = load.Size("disk_free"),
                CacheUsed = load.Size("cache_used"),
            },
            Running = e.StringList("running"),
            Version = e.NonEmptyString("version"),
            LastSeen = e.Time("last_seen"),
            // Only a present, non-null "wake" object means the hub can wake the device.
            Wakeable = e.TryField("wake", out var wake) && wake.ValueKind == JsonValueKind.Object,
        };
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
            Forecast = e.Duration("forecast"),
            Waiting = e.NonEmptyString("waiting"),
            Estimates = e.List("estimates", ReadEstimate),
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
            Busy = e.Bool("busy"),
            Wait = e.Duration("wait"),
            Wake = e.Duration("wake"),
            Finish = e.Duration("finish"),
        };
    }

    public static LocalStatus ReadLocalStatus(JsonElement e) => new()
    {
        Device = e.String("device") ?? "",
        AgentVersion = e.NonEmptyString("agent_version"),
        HubReachable = e.Bool("hub_reachable"),
        Paused = PauseModes.Parse(e.String("paused")),
        Blocked = e.NonEmptyString("blocked"),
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
