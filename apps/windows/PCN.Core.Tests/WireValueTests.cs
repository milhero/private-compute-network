using PCN.Core.Models;
using PCN.Core.Wire;

namespace PCN.Core.Tests;

public class GoDurationTests
{
    [Theory]
    [InlineData("0", 0)]
    [InlineData("0s", 0)]
    [InlineData("-0", 0)]
    [InlineData("1m30s", 90_000)]
    [InlineData("1h0m0s", 3_600_000)]
    [InlineData("2h45m", 9_900_000)]
    [InlineData("1.5s", 1_500)]
    [InlineData(".5s", 500)]
    [InlineData("1.s", 1_000)]
    [InlineData("250ms", 250)]
    [InlineData("-1m", -60_000)]
    [InlineData("+3s", 3_000)]
    [InlineData("1h2m3.5s", 3_723_500)]
    public void Parse_ReadsGoDurations(string text, long milliseconds) =>
        Assert.Equal(TimeSpan.FromMilliseconds(milliseconds), GoDuration.Parse(text));

    [Fact]
    public void Parse_ReadsSubMillisecondUnits()
    {
        Assert.Equal(TimeSpan.FromTicks(15), GoDuration.Parse("1.5us"));
        Assert.Equal(TimeSpan.FromTicks(15), GoDuration.Parse("1.5µs"));
        Assert.Equal(TimeSpan.FromTicks(15), GoDuration.Parse("1.5μs"));
        Assert.Equal(TimeSpan.FromTicks(3), GoDuration.Parse("300ns"));
    }

    [Theory]
    [InlineData(null)]
    [InlineData("")]
    [InlineData("1")]
    [InlineData("s")]
    [InlineData("1x")]
    [InlineData("1d")]
    [InlineData(".s")]
    [InlineData("-")]
    [InlineData("1m 30s")]
    [InlineData("99999999999999h")]
    public void Parse_RejectsWhatGoRejects(string? text) => Assert.Null(GoDuration.Parse(text));

    [Theory]
    [InlineData(0, "0s")]
    [InlineData(90_000, "1m30s")]
    [InlineData(3_600_000, "1h0m0s")]
    [InlineData(1_500, "1.5s")]
    [InlineData(250, "250ms")]
    [InlineData(59_000, "59s")]
    [InlineData(-60_000, "-1m0s")]
    [InlineData(93_784_500, "26h3m4.5s")]
    public void Format_WritesLikeGo(long milliseconds, string expected) =>
        Assert.Equal(expected, GoDuration.Format(TimeSpan.FromMilliseconds(milliseconds)));

    [Fact]
    public void Format_SmallUnits()
    {
        Assert.Equal("1.5µs", GoDuration.Format(TimeSpan.FromTicks(15)));
        Assert.Equal("100ns", GoDuration.Format(TimeSpan.FromTicks(1)));
    }

    [Fact]
    public void FormatThenParse_RoundTrips()
    {
        foreach (var span in new[] { TimeSpan.FromSeconds(1), TimeSpan.FromMinutes(42.5), TimeSpan.FromHours(30), TimeSpan.FromTicks(1234567) })
            Assert.Equal(span, GoDuration.Parse(GoDuration.Format(span)));
    }
}

public class Rfc3339Tests
{
    [Fact]
    public void Parse_ReadsUtcOffsetsAndFractions()
    {
        Assert.Equal(new DateTimeOffset(2026, 12, 17, 21, 10, 4, TimeSpan.Zero), Rfc3339.Parse("2026-12-17T21:10:04Z"));
        Assert.Equal(new DateTimeOffset(2026, 12, 17, 21, 10, 4, TimeSpan.FromHours(-5)), Rfc3339.Parse("2026-12-17T21:10:04-05:00"));
        Assert.Equal(new DateTimeOffset(2026, 12, 17, 21, 10, 4, 500, TimeSpan.Zero), Rfc3339.Parse("2026-12-17T21:10:04.5Z"));
        Assert.Equal(
            new DateTimeOffset(2026, 12, 17, 21, 10, 4, TimeSpan.Zero).AddTicks(1234567),
            Rfc3339.Parse("2026-12-17T21:10:04.123456789Z"));
    }

    [Theory]
    [InlineData(null)]
    [InlineData("")]
    [InlineData("2026-12-17")]
    [InlineData("2026-12-17T21:10:04")]
    [InlineData("2026-13-17T21:10:04Z")]
    [InlineData("2026-12-17T21:10:04Z\n")]
    [InlineData("0001-01-01T00:00:00Z")]
    [InlineData("٢٠٢٦-12-17T21:10:04Z")]
    public void Parse_RejectsMissingAndInvalidTimes(string? text) => Assert.Null(Rfc3339.Parse(text));
}

public class ByteSizeTests
{
    [Theory]
    [InlineData("4G", 4L << 30)]
    [InlineData("512M", 512L << 20)]
    [InlineData("1.5G", 3L << 29)]
    [InlineData("2Gi", 2L << 30)]
    [InlineData("2GiB", 2L << 30)]
    [InlineData("100", 100)]
    [InlineData("1t", 1L << 40)]
    public void Parse_ReadsSizes(string text, long bytes) => Assert.Equal(bytes, ByteSize.Parse(text));

    [Theory]
    [InlineData(null)]
    [InlineData("")]
    [InlineData("-1G")]
    [InlineData("G")]
    [InlineData("lots")]
    public void Parse_RejectsInvalidSizes(string? text) => Assert.Null(ByteSize.Parse(text));
}
