using System.Text;
using PCN.Core.Models;
using PCN.Core.Settings;

namespace PCN.Core.Tests;

public class SettingsTests
{
    [Fact]
    public void MissingOrDamagedFile_GivesDefaults()
    {
        using var dir = new TempDir();
        var store = new SettingsStore(dir.File("settings.json"));
        Assert.Equal(new AppSettings(), store.Load());

        File.WriteAllText(store.Path, "{ not json");
        Assert.Equal(new AppSettings(), store.Load());

        var defaults = new AppSettings();
        Assert.True(defaults.NotifyOnFinish);
        Assert.Equal(PauseMode.AfterJob, defaults.PauseChoice);
        Assert.Null(defaults.WakeTarget);
    }

    [Fact]
    public void SaveAndLoad_RoundTrip()
    {
        using var dir = new TempDir();
        var store = new SettingsStore(Path.Combine(dir.Path, "tray", "settings.json"));
        var settings = new AppSettings { NotifyOnFinish = false, PauseChoice = PauseMode.Now, WakeTarget = "workstation" };

        store.Save(settings);

        Assert.Equal(settings, store.Load());
        Assert.False(File.Exists(store.Path + ".tmp"));
    }

    [Fact]
    public void Parse_IgnoresOddValues()
    {
        var settings = SettingsStore.Parse(Encoding.UTF8.GetBytes("""{"notifyOnFinish": "no", "pauseChoice": "", "wakeTarget": 3, "other": true}"""));
        Assert.Equal(new AppSettings(), settings);
    }

    [Fact]
    public void DefaultPath_IsUnderLocalAppData()
    {
        var root = Path.Combine(Path.GetTempPath(), "LocalAppData");
        Assert.Equal(
            Path.Combine(root, "Private Compute Network", "tray", "settings.json"),
            SettingsStore.DefaultPath(name => name == "LOCALAPPDATA" ? root : null));
    }

    [Fact]
    public void StartupCommand_QuotesThePathAndStartsInTheBackground()
    {
        var exe = Path.Combine(Path.GetTempPath(), "Private Compute Network", "PCN.Tray.exe");
        var command = StartupCommand.For(exe);

        Assert.Equal($"\"{exe}\" --background", command);
        Assert.True(StartupCommand.Matches(command, exe));
        Assert.True(StartupCommand.Matches(command.ToUpperInvariant(), exe)); // Windows paths ignore case
        Assert.False(StartupCommand.Matches(StartupCommand.For(exe + ".old"), exe));
        Assert.False(StartupCommand.Matches(null, exe));
        Assert.False(StartupCommand.Matches("\"unterminated", exe));
    }
}
