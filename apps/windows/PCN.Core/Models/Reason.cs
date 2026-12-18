namespace PCN.Core.Models;

/// <summary>
/// Why something does not happen, as a code the app translates and arguments that fill in the
/// details (see "Reason codes" in docs/api.md). It always comes next to the hub's English text,
/// which the app shows for a code it does not know.
/// </summary>
public sealed record Reason(string Code, IReadOnlyDictionary<string, string> Args)
{
    public string? Arg(string name) => Args.TryGetValue(name, out var value) ? value : null;
}
