using System.Globalization;
using PCN.Core.Display;
using PCN.Core.Models;

namespace PCN.Core.Tests;

public class DeviceSlidersTests
{
    private const long G = DeviceSliders.GiB;

    private static LocalSettings S(int cpus = 16, long memory = 24 * G, double cpuLimit = 0, long memoryLimit = 0,
        long cache = 20 * G, long free = 100 * G, long used = 3 * G) => new()
    {
        Limits = new LocalLimits { Cpus = cpuLimit, Memory = memoryLimit },
        CacheLimit = cache,
        Hardware = new LocalHardware { Cpus = cpus, Memory = memory, DiskFree = free, CacheUsed = used },
    };

    [Fact]
    public void ProcessorRunsFromOneToTheCores()
    {
        Assert.Equal((1, 16), DeviceSliders.Cpus(S()));
        Assert.Equal((1, 1), DeviceSliders.Cpus(S(cpus: 0)));
    }

    [Theory]
    [InlineData(0, 16)]
    [InlineData(3.6, 4)]
    [InlineData(40, 16)]
    public void ProcessorValueIsAllCoresWithoutALimitAndStaysInRange(double limit, int value) =>
        Assert.Equal(value, DeviceSliders.CpuValue(S(cpuLimit: limit)));

    [Fact]
    public void MemoryLeavesTwoGigabytesToTheSystem()
    {
        Assert.Equal((1, 22), DeviceSliders.MemoryGiB(S()));
        Assert.Equal((1, 1), DeviceSliders.MemoryGiB(S(memory: 2 * G)));
    }

    [Theory]
    [InlineData(0L, 22)]
    [InlineData(8L * G, 8)]
    [InlineData(64L * G, 22)]
    public void MemoryValueIsTheTopWithoutALimit(long limit, int value) =>
        Assert.Equal(value, DeviceSliders.MemoryValue(S(memoryLimit: limit)));

    [Fact]
    public void CacheRunsFromTwoGigabytesToWhatTheDiskCouldHold()
    {
        Assert.Equal((2, 103), DeviceSliders.CacheGiB(S()));
        Assert.Equal((2, 200), DeviceSliders.CacheGiB(S(cache: 200 * G, free: 10 * G)));
        Assert.Equal(20, DeviceSliders.CacheValue(S()));
    }

    [Fact]
    public void GigabytesBecomeBytes() => Assert.Equal(8 * G, DeviceSliders.Bytes(8));

    private static Texts For(string language) =>
        new(new ReswStrings(language), CultureInfo.GetCultureInfo(language), PeriodTests.Berlin);

    [Fact]
    public void LimitsSayWhatTheyAreOf()
    {
        Assert.Equal("4 von 16 Kernen", For("de-DE").OfCores(4, 16));
        Assert.Equal("4 of 16 cores", For("en-US").OfCores(4, 16));
        Assert.Equal("8 GB von 24 GB für WSL", For("de-DE").OfMemory(8 * G, 24 * G, wsl: true));
        Assert.Equal("8 GB of 24 GB", For("en-US").OfMemory(8 * G, 24 * G, wsl: false));
        // WSL shows a little less than .wslconfig gives it; the line names the configured amount.
        Assert.Equal("8 GB von 24 GB für WSL", For("de-DE").OfMemory(8 * G, 24 * G - 600L * 1024 * 1024, wsl: true));
    }

    [Fact]
    public void MemoryInWslNamesWhatThePcHas()
    {
        Assert.Equal("21 GB von 24 GB für WSL (der PC hat 32 GB)", For("de-DE").OfMemory(21 * G, 24 * G - 1, wsl: true, host: 32 * G - 1));
        Assert.Equal("21 GB of 24 GB for WSL (this PC has 32 GB)", For("en-US").OfMemory(21 * G, 24 * G, wsl: true, host: 32 * G));
        Assert.Equal("8 GB of 24 GB", For("en-US").OfMemory(8 * G, 24 * G, wsl: false, host: 32 * G));
    }

    [Fact]
    public void ModesHaveNamesAndDetails()
    {
        var de = For("de-DE");
        Assert.Equal("Volle Leistung", de.ModeName(WhileActive.Full));
        Assert.Equal("Nur wenn ich weg bin", de.ModeName(WhileActive.Away));
        Assert.False(string.IsNullOrEmpty(de.ModeDetail(WhileActive.Gentle)));
    }
}
