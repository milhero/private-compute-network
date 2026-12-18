using System.Text;
using PCN.Core.LocalApi;

namespace PCN.Core.Tests;

public class LocalApiConfigTests
{
    private const string Token = "4f1c2b7e9a0d4c3b8e6f5a2d1c0b9e8f7a6d5c4b3e2f1a0d9c8b7e6f5a4d3c2b";

    private static LocalApiConfig Parse(string json) => LocalApiConfig.Parse(Encoding.UTF8.GetBytes(json));

    private static ConfigProblem ProblemOf(Action action) =>
        Assert.Throws<BackendException>(action) is { Kind: BackendErrorKind.NotConfigured } e
            ? e.ConfigProblem
            : throw new InvalidOperationException("Expected a NotConfigured error.");

    [Theory]
    [InlineData("http://127.0.0.1:7444")]
    [InlineData("http://127.0.0.2:7444")]
    [InlineData("http://localhost:7444")]
    [InlineData("http://[::1]:7444")]
    [InlineData("https://127.0.0.1:7444/pcn/")]
    public void Parse_AcceptsLoopbackAddresses(string url)
    {
        var config = Parse($$"""{"url": "{{url}}", "token": "{{Token}}", "extra": 1}""");
        Assert.Equal(new Uri(url), config.Url);
        Assert.Equal(Token, config.Token);
    }

    [Theory]
    [InlineData("""{"url": "http://192.0.2.10:7444", "token": "t"}""")]
    [InlineData("""{"url": "http://agent.example:7444", "token": "t"}""")]
    [InlineData("""{"url": "ftp://127.0.0.1:7444", "token": "t"}""")]
    [InlineData("""{"url": "127.0.0.1:7444", "token": "t"}""")]
    [InlineData("""{"url": "http://127.0.0.1:7444", "token": ""}""")]
    [InlineData("""{"url": "http://127.0.0.1:7444"}""")]
    [InlineData("""{"token": "t"}""")]
    [InlineData("""{"url": 7444, "token": "t"}""")]
    [InlineData("[]")]
    [InlineData("{")]
    [InlineData("")]
    public void Parse_RejectsUnusableFiles(string json) => Assert.Equal(ConfigProblem.Invalid, ProblemOf(() => Parse(json)));

    [Fact]
    public void Load_MissingFileOrFolderMeansNotSetUp()
    {
        using var dir = new TempDir();
        Assert.Equal(ConfigProblem.Missing, ProblemOf(() => LocalApiConfig.Load(dir.File("local-api.json"))));
        Assert.Equal(ConfigProblem.Missing, ProblemOf(() => LocalApiConfig.Load(Path.Combine(dir.Path, "gone", "local-api.json"))));
    }

    [Fact]
    public void Load_ReadsTheFile()
    {
        using var dir = new TempDir();
        var path = dir.WriteConfig("http://127.0.0.1:7444", Token);
        Assert.Equal(new LocalApiConfig(new Uri("http://127.0.0.1:7444"), Token), LocalApiConfig.Load(path));
    }

    [Fact]
    public void ToString_LeavesTheTokenOut()
    {
        var config = new LocalApiConfig(new Uri("http://127.0.0.1:7444"), Token);
        Assert.DoesNotContain(Token, config.ToString());
        Assert.Contains("127.0.0.1:7444", config.ToString());
    }

    [Fact]
    public void DefaultDirectory_UsesLocalAppDataOrTheOverride()
    {
        var root = Path.Combine(Path.GetTempPath(), "LocalAppData");
        string? Env(string name) => name == "LOCALAPPDATA" ? root : null;
        Assert.Equal(Path.Combine(root, "Private Compute Network", "config"), LocalApiConfig.DefaultDirectory(Env));
        Assert.Equal(Path.Combine(root, "Private Compute Network", "config", "local-api.json"), LocalApiConfig.DefaultFile(Env));

        var custom = Path.Combine(Path.GetTempPath(), "pcn-custom");
        string? Override(string name) => name switch
        {
            LocalApiConfig.ConfigDirVariable => custom,
            "LOCALAPPDATA" => root,
            _ => null,
        };
        Assert.Equal(custom, LocalApiConfig.DefaultDirectory(Override));
        Assert.Equal(Path.Combine(custom, "local-api.json"), LocalApiConfig.DefaultFile(Override));

        // An empty override counts as not set.
        string? Empty(string name) => name == LocalApiConfig.ConfigDirVariable ? "" : Env(name);
        Assert.Equal(Path.Combine(root, "Private Compute Network", "config"), LocalApiConfig.DefaultDirectory(Empty));
    }

    [Fact]
    public void OneCopyPerAgent()
    {
        Assert.Equal("PrivateComputeNetwork.Tray", LocalApiConfig.InstanceKey(null));
        Assert.Equal("PrivateComputeNetwork.Tray", LocalApiConfig.InstanceKey(""));
        var other = LocalApiConfig.InstanceKey(@"C:\pcn-mock\config");
        Assert.StartsWith("PrivateComputeNetwork.Tray.", other);
        Assert.Equal(other, LocalApiConfig.InstanceKey(@"c:\PCN-MOCK\config"));
        Assert.NotEqual(other, LocalApiConfig.InstanceKey(@"C:\pcn-mock\other"));
    }
}
