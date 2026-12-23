using PCN.Core.State;

namespace PCN.Core.Tests;

public sealed class SetupTests : IDisposable
{
    private readonly string root = Directory.CreateTempSubdirectory("pcn-setup-").FullName;

    public void Dispose() => Directory.Delete(root, recursive: true);

    private void Add(params string[] names)
    {
        foreach (var name in names) File.WriteAllText(Path.Combine(root, name), "");
    }

    [Fact]
    public void NeedsAllPrograms()
    {
        var setup = new Setup(root, root);
        Add("pcn.exe", "pcn-hub.exe");
        Assert.Equal(SetupState.Unavailable, setup.State);
        Add("pcn-agent.exe");
        Assert.Equal(SetupState.Ready, setup.State);
    }

    [Fact]
    public void APcThatOnlySendsIsSetUp()
    {
        Add("pcn.exe", "pcn-hub.exe", "pcn-agent.exe", "client.crt");
        Assert.Equal(SetupState.SendsOnly, new Setup(root, root).State);
    }

    [Fact]
    public async Task TheModelNoticesWhenItChanges()
    {
        var now = SetupState.Ready;
        await using var model = new NetworkModel(new FakeBackend(), new NetworkModelOptions { Setup = () => now });
        await model.RefreshAsync(TestContext.Current.CancellationToken);
        Assert.True(model.State.OffersSetup);

        now = SetupState.SendsOnly;
        await model.RefreshAsync(TestContext.Current.CancellationToken);
        Assert.False(model.State.OffersSetup);
        Assert.Equal(SetupState.SendsOnly, model.State.Setup);
    }
}
