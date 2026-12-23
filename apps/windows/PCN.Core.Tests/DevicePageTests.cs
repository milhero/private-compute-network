using System.Globalization;
using PCN.Core.Display;
using PCN.Core.Models;
using PCN.Core.Wire;

namespace PCN.Core.Tests;

/// <summary>The same cases as in the Mac app's DevicePageTests: both apps have to show the same.</summary>
public class DevicePageTests
{
    private static readonly TimeZoneInfo Berlin = PeriodTests.Berlin;
    private static readonly Texts De = new(new ReswStrings("de-DE"), CultureInfo.GetCultureInfo("de-DE"), Berlin);
    private static readonly DateTimeOffset Now = new(2026, 12, 23, 18, 34, 20, TimeSpan.Zero);

    private static DeviceMeasurements Measured() => WireFormat.ParseMeasurements(Fixture.Bytes("measurements.json"));

    private static Device Pc(string rest = "") => WireFormat.ParseDevices(System.Text.Encoding.UTF8.GetBytes($$"""
        [{"name": "pc", "online": true, "limits": {"max_jobs": 11, "cpus": 11, "memory": 26843545600, "gpu": true},
          "load": {"cpu_percent": 12.5, "cores": 12, "mem_free": 1, "mem_total": 2, "host_mem_free": 8589934592, "host_mem_total": 34359738368,
                   "disk_free": 936302870528, "cache_used": 2468432901, "sensors": {"gpu_percent": 3, "gpu_temp": 48.9, "gpu_watts": 20.85} } {{rest}} }]
        """)).Single();

    [Fact]
    public void ReadsWhatTheHubMeasured()
    {
        var measured = Measured();
        // A point without a time, a value without samples and one that is no list are left out.
        Assert.Equal(3, measured.Points.Count);
        Assert.Equal(new Measure(6, 90), measured.Points[0].Values["gpu_percent"]);
        Assert.Equal(["cpu_percent"], measured.Points[1].Values.Keys);
        Assert.Equal(["cpu_percent"], measured.Points[2].Values.Keys);
        Assert.Equal((0.7, 59, 3), (measured.Slowdown, measured.Runs, measured.Influences.Count));
        var none = WireFormat.ParseMeasurements("""{"device": "vps", "points": null}"""u8.ToArray());
        Assert.Empty(none.Points);
    }

    [Fact]
    public void AnHourHasOneStepPerMinuteAndGapsWhereNothingWasMeasured()
    {
        var curves = DevicePage.Curves(Measured(), Pc(), DeviceSpan.Hour, Now, Berlin);
        Assert.Equal((60, new DateTimeOffset(2026, 12, 23, 17, 35, 0, TimeSpan.Zero)), (curves.Count, curves.Start));
        Assert.Equal(["cpu_percent", "gpu_percent", "memory"], curves.Load.Select(l => l.Sensor));
        Assert.Equal(["gpu_temp"], curves.Heat.Select(l => l.Sensor));
        var cpu = curves.Load[0].Points;
        Assert.Equal((null, 20d, 60d, null, 30d), (cpu[25], cpu[26], cpu[27], cpu[28], cpu[56]));
        // 8 of 32 GiB are free: three quarters are in use. The memory is that of the PC, not of its WSL part.
        Assert.Equal(75, curves.Load[2].Points[26]!.Value, 6);
        Assert.Equal(["18:40", "18:50", "19:00", "19:10", "19:20", "19:30"], curves.Ticks.Select(t => De.CurveTick(DeviceSpan.Hour, t)));
        Assert.Equal("19:01: CPU 20 % · GPU 90 % · Speicher 75 %", De.CurveTip(curves, curves.Load, 26));
        Assert.Equal("19:01: GPU 50 °C", De.CurveTip(curves, curves.Heat, 26));
        Assert.Null(De.CurveTip(curves, curves.Load, 25));
    }

    [Fact]
    public void ADayJoinsTenMinutesByTheirSamples()
    {
        var curves = DevicePage.Curves(Measured(), Pc(), DeviceSpan.Day, Now, Berlin);
        Assert.Equal(144, curves.Count);
        // 6 samples of 20 and 2 of 60.
        Assert.Equal(30, curves.Load[0].Points[^4]!.Value, 6);
        Assert.Equal(["21:00", "00:00", "03:00", "06:00", "09:00", "12:00", "15:00", "18:00"], curves.Ticks.Select(t => De.CurveTick(DeviceSpan.Day, t)));
    }

    [Fact]
    public void AWeekIsMarkedInTheMiddleOfEachDayAlsoWhenTheClocksChange()
    {
        // The clocks go back in the night to Sunday, 25 October 2026.
        var now = new DateTimeOffset(2026, 10, 27, 12, 0, 0, TimeSpan.Zero);
        var curves = DevicePage.Curves(new DeviceMeasurements(), Pc(), DeviceSpan.Week, now, Berlin);
        Assert.Equal(168, curves.Count);
        Assert.Empty(curves.Load);
        Assert.All(curves.Ticks, t => Assert.Equal(12, TimeZoneInfo.ConvertTime(t, Berlin).Hour));
        Assert.Equal(["Mi", "Do", "Fr", "Sa", "So", "Mo", "Di"], curves.Ticks.Select(t => De.CurveTick(DeviceSpan.Week, t)));
        Assert.Equal((0d, 1d), (curves.Position(curves.Start), curves.Position(curves.Start.AddDays(7))));
    }

    [Fact]
    public void FiguresTellWhatIsInUseNow()
    {
        Assert.Equal([
            ("Prozessor", "13 %", "12 Kerne"),
            ("Grafikkarte", "3 %", "49 °C · 21 W"),
            ("Speicher frei", De.Bytes(8L << 30), "von " + De.Bytes(32L << 30)),
            ("Festplatte frei", De.Bytes(936302870528), De.Bytes(2468432901) + " Cache"),
        ], De.DeviceFigures(Pc()));
        // Away, the last values would look like current ones.
        Assert.Empty(De.DeviceFigures(Pc() with { Online = false }));
        // A server without a graphics card has no figure for one.
        Assert.DoesNotContain(De.DeviceFigures(Pc() with { Load = new DeviceLoad { CpuPercent = 5 } }), f => f.Title == "Grafikkarte");
    }

    [Fact]
    public void LimitsNameTheProjectsOfADeviceThatTakesOnlySome()
    {
        Assert.Equal([("Kerne", "11 von 12"), ("Speicher", De.Bytes(25L << 30)), ("Grafikkarte", "ja"), ("Gleichzeitig", "11 Jobs"), ("Projekte", "alle")],
            De.DeviceLimits(Pc()));
        Assert.Equal(("Projekte", "web-shop, image-tools"), De.DeviceLimits(Pc(""", "projects": ["web-shop", "image-tools"]"""))[^1]);
    }

    [Fact]
    public void SlowsNamesTheStrongestFirstAndLeavesOutNoise()
    {
        Assert.Equal([
            "Nutzen mehrere Jobs zusammen alle Kerne, dauert jeder etwa 70 % länger.",
            "Grafiktemperatur: Bei 48 °C statt 40 °C dauert ein Job 12 % kürzer.",
            $"Ausgelagerter Speicher: Bei {De.Bytes(24536678)} statt {De.Bytes(15309210)} dauert ein Job 4 % länger.",
        ], De.DeviceSlows(Pc(), Measured()).Select(line => line.Replace('\u00a0', ' ')));
        Assert.Contains("70\u00a0% länger", De.DeviceSlows(Pc(), Measured())[0]);
        // One job at a time never has another beside it.
        var single = Pc() with { Limits = new DeviceLimits { MaxJobs = 1 } };
        Assert.Equal(["Noch hat kein Messwert die Dauer klar verändert (3 Läufe bisher)."],
            De.DeviceSlows(single, new DeviceMeasurements { Slowdown = 0.7, Runs = 3 }));
    }

    [Fact]
    public void AnUnknownSensorKeepsItsName()
    {
        Assert.Equal("fan speed", De.SensorName("fan_speed"));
        Assert.Equal("1,5", De.SensorValue("load1", 1.5));
        Assert.Equal(De.Bytes(1 << 20) + "/s", De.SensorValue("net_in", 1 << 20));
    }
}
