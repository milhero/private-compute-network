namespace PCN.Core.State;

/// <summary>Whether this PC can be set up from the app, which the installer puts next to the programs.</summary>
public enum SetupState
{
    /// <summary>The programs are not next to the app, as after build.ps1.</summary>
    Unavailable,
    /// <summary>This PC is in a network but runs no jobs, so there is no agent to ask.</summary>
    SendsOnly,
    Ready,
}

/// <summary>What the app knows about the setup of this PC while there is no local-api.json, which the agent
/// writes when it starts for the first time.</summary>
public sealed class Setup(string programs, string config)
{
    private static readonly string[] Needed = ["pcn.exe", "pcn-hub.exe", "pcn-agent.exe"];

    /// <summary>The folder with pcn.exe.</summary>
    public string Programs { get; } = programs;

    public SetupState State =>
        File.Exists(Path.Combine(config, "client.crt")) ? SetupState.SendsOnly
        : Needed.All(p => File.Exists(Path.Combine(Programs, p))) ? SetupState.Ready
        : SetupState.Unavailable;
}
