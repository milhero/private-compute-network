namespace PCN.Core.Models;

public enum InvitationState
{
    /// <summary>Waits for a device.</summary>
    Open,
    /// <summary>A device waits and shows its number.</summary>
    Answered,
    Confirmed,
    /// <summary>Ended after too many wrong numbers.</summary>
    Refused,
}

/// <summary>An invitation for one new device. Mirrors <c>api.Invitation</c>; only the fields the app shows are kept.</summary>
public sealed record Invitation
{
    public required string Id { get; init; }
    public InvitationState State { get; init; }
    /// <summary>What to type on the new device. Only the answer to the request has it.</summary>
    public string? Code { get; init; }
    /// <summary>What the device that answered says about itself.</summary>
    public string Device { get; init; } = "";
    public string System { get; init; } = "";
    /// <summary>A removed device had the same name; the new one takes its place.</summary>
    public bool Replaces { get; init; }
    public int TriesLeft { get; init; }
    public DateTimeOffset? Expires { get; init; }
}

/// <summary>What a new device is for. The roles are those of <c>pcn invite</c> (internal/invite).</summary>
public enum DevicePurpose
{
    Both,
    Run,
    RunApp,
    Send,
    HomeAssistant,
}

public static class DevicePurposes
{
    /// <summary>Only a computer somebody works on may add and remove devices.</summary>
    public static bool MayManage(this DevicePurpose purpose) => purpose is DevicePurpose.Both or DevicePurpose.Send;

    /// <summary>The program that joins: the agent where jobs run, else the command line. Home Assistant asks for the code itself.</summary>
    public static string? Program(this DevicePurpose purpose) => purpose switch
    {
        DevicePurpose.HomeAssistant => null,
        DevicePurpose.Send => "pcn",
        _ => "pcn-agent",
    };

    public static IReadOnlyList<string> Roles(this DevicePurpose purpose, bool managing)
    {
        string[] roles = purpose switch
        {
            DevicePurpose.Run => ["agent"],
            DevicePurpose.RunApp => ["agent", "operator"],
            DevicePurpose.Send => ["client"],
            DevicePurpose.HomeAssistant => ["observer"],
            _ => ["agent", "client"],
        };
        return managing && purpose.MayManage() ? [.. roles, "admin"] : roles;
    }
}
