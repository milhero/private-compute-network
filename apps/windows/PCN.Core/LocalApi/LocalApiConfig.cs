using System.Net;
using System.Text.Json;

namespace PCN.Core.LocalApi;

/// <summary>
/// Address and token of the local agent's API: <c>{"url": "http://127.0.0.1:7444", "token": "..."}</c>.
/// Under WSL2 the agent writes a copy of this file to the Windows user's folder, because the app
/// cannot read the service's own folder. The token changes whenever the agent restarts.
/// </summary>
public sealed record LocalApiConfig(Uri Url, string Token)
{
    public const string FileName = "local-api.json";

    /// <summary>Environment variable that points the app at another folder holding local-api.json.</summary>
    public const string ConfigDirVariable = "PCN_CONFIG_DIR";

    /// <summary>
    /// The key that keeps the app to one copy. A copy pointed at another agent through
    /// <c>PCN_CONFIG_DIR</c> gets a key of its own, so it can run beside the usual one.
    /// </summary>
    public static string InstanceKey(string? configDir)
    {
        const string key = "PrivateComputeNetwork.Tray";
        if (string.IsNullOrEmpty(configDir)) return key;
        var hash = System.Security.Cryptography.SHA256.HashData(System.Text.Encoding.UTF8.GetBytes(configDir.ToUpperInvariant()));
        return key + "." + Convert.ToHexString(hash, 0, 6);
    }

    /// <summary>
    /// <c>%LOCALAPPDATA%\Private Compute Network\config</c>, or the folder in <c>PCN_CONFIG_DIR</c>.
    /// </summary>
    public static string DefaultDirectory(Func<string, string?>? environment = null)
    {
        environment ??= Environment.GetEnvironmentVariable;
        if (environment(ConfigDirVariable) is { Length: > 0 } custom)
            return Environment.ExpandEnvironmentVariables(custom);
        var localAppData = environment("LOCALAPPDATA") is { Length: > 0 } fromEnvironment
            ? fromEnvironment
            : Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
        return Path.Combine(localAppData, "Private Compute Network", "config");
    }

    public static string DefaultFile(Func<string, string?>? environment = null) =>
        Path.Combine(DefaultDirectory(environment), FileName);

    /// <summary>Reads and checks the file. Throws <see cref="BackendException"/> (NotConfigured) when it is missing or unusable.</summary>
    public static LocalApiConfig Load(string path)
    {
        byte[] data;
        try
        {
            data = File.ReadAllBytes(path);
        }
        catch (Exception e) when (e is FileNotFoundException or DirectoryNotFoundException)
        {
            throw BackendException.NotConfigured(ConfigProblem.Missing, e);
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            throw BackendException.NotConfigured(ConfigProblem.Unreadable, e);
        }
        return Parse(data);
    }

    /// <summary>
    /// Accepts only an http(s) URL on a loopback address and a non-empty token. The agent itself
    /// refuses to serve this API anywhere else, and the token must never leave the machine.
    /// </summary>
    public static LocalApiConfig Parse(ReadOnlyMemory<byte> utf8)
    {
        string? url, token;
        try
        {
            using var doc = JsonDocument.Parse(utf8);
            var root = doc.RootElement;
            if (root.ValueKind != JsonValueKind.Object) throw BackendException.NotConfigured(ConfigProblem.Invalid);
            url = root.TryGetProperty("url", out var u) && u.ValueKind == JsonValueKind.String ? u.GetString() : null;
            token = root.TryGetProperty("token", out var t) && t.ValueKind == JsonValueKind.String ? t.GetString() : null;
        }
        catch (JsonException e)
        {
            throw BackendException.NotConfigured(ConfigProblem.Invalid, e);
        }

        if (string.IsNullOrEmpty(token)
            || !Uri.TryCreate(url, UriKind.Absolute, out var uri)
            || uri.Scheme is not ("http" or "https")
            || !IsLoopback(uri))
        {
            throw BackendException.NotConfigured(ConfigProblem.Invalid);
        }
        return new LocalApiConfig(uri, token);
    }

    private static bool IsLoopback(Uri uri) =>
        uri.IsLoopback || (IPAddress.TryParse(uri.IdnHost, out var ip) && IPAddress.IsLoopback(ip));

    /// <summary>Leaves the token out, so the config can never end up in a log by accident.</summary>
    public override string ToString() => $"LocalApiConfig {{ Url = {Url} }}";
}
