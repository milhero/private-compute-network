using System.Globalization;
using PCN.Core.Display;
using Xunit;

namespace PCN.Core.Tests;

public class DatePatternTests
{
    [Theory]
    [InlineData("de-DE", "{day.integer(2)}.{month.integer(2)}.{year.full}")]
    [InlineData("en-US", "{month.integer}/{day.integer}/{year.full}")]
    [InlineData("en-GB", "{day.integer(2)}/{month.integer(2)}/{year.full}")]
    public void ShortDatesBecomePickerPatterns(string culture, string pattern) =>
        Assert.Equal(pattern, DatePattern.ForPicker(CultureInfo.GetCultureInfo(culture)));

    [Fact]
    public void UnknownLettersAreKeptAsText() =>
        Assert.Equal("{year.full}-{month.integer(2)}-{day.integer(2)}", DatePattern.ForPicker("yyyy-MM-dd"));
}
