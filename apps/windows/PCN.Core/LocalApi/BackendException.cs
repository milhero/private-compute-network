using PCN.Core.Models;
using PCN.Core.Wire;

namespace PCN.Core.LocalApi;

/// <summary>Everything that can go wrong when talking to the local agent, reduced to the cases the app treats differently.</summary>
public enum BackendErrorKind
{
    /// <summary>local-api.json is missing, unreadable or invalid: the agent is not set up or not running.</summary>
    NotConfigured,
    /// <summary>Nothing answers at the configured address, or it answers too slowly.</summary>
    AgentUnreachable,
    /// <summary>The agent rejected the token (401/403).</summary>
    Unauthorized,
    /// <summary>The agent answered, but cannot reach the hub (502 <c>hub_unreachable</c>).</summary>
    HubUnreachable,
    /// <summary>The route does not exist on this agent version (404, 405 or 501).</summary>
    Unavailable,
    /// <summary>Any other non-2xx answer.</summary>
    Server,
    /// <summary>The answer could not be understood.</summary>
    InvalidResponse,
}

/// <summary>Why local-api.json could not be used.</summary>
public enum ConfigProblem
{
    None,
    Missing,
    Unreadable,
    Invalid,
}

public sealed class BackendException : Exception
{
    public BackendErrorKind Kind { get; }
    public ConfigProblem ConfigProblem { get; }
    /// <summary>The HTTP status, for <see cref="BackendErrorKind.Server"/> and other answered requests.</summary>
    public int? Status { get; }
    /// <summary>The <c>APIError.code</c> of the answer, if it had one.</summary>
    public string? Code { get; }
    /// <summary>A message per refused field, when the agent turned down a settings change.</summary>
    public IReadOnlyDictionary<string, string> Fields { get; init; } = new Dictionary<string, string>();
    /// <summary>Why the hub refused, when it said so as a code, e.g. what keeps a job off a device.</summary>
    public Reason? Reason { get; init; }
    /// <summary>The connection failed or broke (as opposed to timing out): the agent may have restarted.</summary>
    internal bool ConnectionFailed { get; init; }

    public BackendException(BackendErrorKind kind, string message, Exception? inner = null,
        ConfigProblem configProblem = ConfigProblem.None, int? status = null, string? code = null)
        : base(message, inner)
    {
        Kind = kind;
        ConfigProblem = configProblem;
        Status = status;
        Code = code;
    }

    public static BackendException NotConfigured(ConfigProblem problem, Exception? inner = null) =>
        new(BackendErrorKind.NotConfigured, $"Local API file not usable: {problem}.", inner, configProblem: problem);

    /// <summary>Maps a non-2xx status and its body to an error.</summary>
    public static BackendException FromStatus(int status, ReadOnlyMemory<byte> body)
    {
        var error = WireFormat.TryParseApiError(body);
        var kind = error?.Code == ApiError.HubUnreachableCode
            ? BackendErrorKind.HubUnreachable
            : status switch
            {
                401 or 403 => BackendErrorKind.Unauthorized,
                404 or 405 or 501 => BackendErrorKind.Unavailable,
                502 or 503 or 504 => BackendErrorKind.HubUnreachable,
                _ => BackendErrorKind.Server,
            };
        return new BackendException(kind, $"The agent answered {status}{(error is null ? "" : " " + error.Code)}.",
            status: status, code: error?.Code)
        {
            Fields = error?.Fields ?? new Dictionary<string, string>(),
            Reason = error?.Reason,
        };
    }
}
