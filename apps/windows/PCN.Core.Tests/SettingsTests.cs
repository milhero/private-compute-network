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
        Assert.False(defaults.NotifyOnFinish);
        Assert.True(defaults.NotifyOnFail);
        Assert.True(defaults.CloseToTray);
        Assert.Equal((AppLanguage.System, FormatSource.Language, AppTheme.System, FontSize.Normal),
            (defaults.Language, defaults.Formats, defaults.Theme, defaults.FontSize));
        Assert.Null(defaults.Window);
        Assert.Equal(PauseMode.AfterJob, defaults.PauseChoice);
        Assert.Null(defaults.WakeTarget);
    }

    [Fact]
    public void SaveAndLoad_RoundTrip()
    {
        using var dir = new TempDir();
        var store = new SettingsStore(Path.Combine(dir.Path, "tray", "settings.json"));
        var settings = new AppSettings
        {
            NotifyOnFinish = true, NotifyOnFail = false, PauseChoice = PauseMode.Now, WakeTarget = "workstation",
            Language = AppLanguage.De, Formats = FormatSource.System, Theme = AppTheme.Dark,
            FontSize = FontSize.Large, CloseToTray = false, Window = new WindowBounds(-1800, 40, 1300, 800, true),
        };

        store.Save(settings);

        Assert.Equal(settings, store.Load());
        Assert.False(File.Exists(store.Path + ".tmp"));
    }

    [Fact]
    public void SettledJobsAreKeptOnceAndNotForever()
    {
        var settings = new AppSettings().Settle(["a", "b"]).Settle(["a"]);
        Assert.Equal(["a", "b"], SettingsStore.Parse(SettingsStore.Serialize(settings)).Settled);
        var many = settings.Settle(Enumerable.Range(0, 200).Select(i => "j" + i));
        Assert.Equal((100, "j199"), (many.Settled.Count, many.Settled[^1]));
    }

    [Fact]
    public void Parse_IgnoresOddValues()
    {
        var settings = SettingsStore.Parse(Encoding.UTF8.GetBytes("""{"notifyOnFinish": "no", "pauseChoice": "", "wakeTarget": 3, "other": true}"""));
        Assert.Equal(new AppSettings(), settings);
    }

    [Theory]
    [InlineData("true", true, true)]
    [InlineData("false", false, false)]
    public void OldNotifySwitchCoveredBoth(string old, bool finish, bool fail)
    {
        var settings = SettingsStore.Parse(Encoding.UTF8.GetBytes($$"""{"notifyOnFinish": {{old}}, "pauseChoice": "now"}"""));
        Assert.Equal((finish, fail, PauseMode.Now), (settings.NotifyOnFinish, settings.NotifyOnFail, settings.PauseChoice));
    }

    [Fact]
    public void OldFileWithoutTheSwitchGetsTheNewDefaults()
    {
        var settings = SettingsStore.Parse(Encoding.UTF8.GetBytes("""{"pauseChoice": "now"}"""));
        Assert.Equal((false, true), (settings.NotifyOnFinish, settings.NotifyOnFail));
    }

    [Fact]
    public void NewFilesKeepTheTwoSwitchesApart()
    {
        var bytes = SettingsStore.Serialize(new AppSettings { NotifyOnFinish = true, NotifyOnFail = false });
        Assert.Contains("\"version\": 2", Encoding.UTF8.GetString(bytes));
        Assert.Equal((true, false), (SettingsStore.Parse(bytes).NotifyOnFinish, SettingsStore.Parse(bytes).NotifyOnFail));
    }

    [Fact]
    public void UnknownValuesFallBack()
    {
        var settings = SettingsStore.Parse(Encoding.UTF8.GetBytes("""{"version": 2, "accent": "green", "theme": "sepia", "language": "fr"}"""));
        Assert.Equal((AppTheme.System, AppLanguage.System), (settings.Theme, settings.Language));
    }

    [Fact]
    public void WindowOffEveryScreenIsDropped()
    {
        ScreenArea[] screens = [new(0, 0, 2560, 1400), new(2560, 0, 1920, 1040)];
        var onSecond = new WindowBounds(3000, 100, 1200, 760, false);
        Assert.Equal(onSecond, WindowPlacement.Fit(onSecond, screens));
        Assert.Null(WindowPlacement.Fit(new WindowBounds(-3000, 100, 1200, 760, false), screens));
        // Only a sliver visible: the title bar cannot be reached, so the window opens at the default place.
        Assert.Null(WindowPlacement.Fit(new WindowBounds(4460, 100, 1200, 760, false), screens));
        Assert.Null(WindowPlacement.Fit(null, screens));
    }

    [Fact]
    public void WindowLargerThanItsScreenShrinksToIt()
    {
        var fitted = WindowPlacement.Fit(new WindowBounds(100, 50, 3000, 2000, false), [new ScreenArea(0, 0, 1920, 1040)]);
        Assert.Equal(new WindowBounds(0, 0, 1920, 1040, false), fitted);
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
