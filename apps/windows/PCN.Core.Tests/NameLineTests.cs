using PCN.Core.Display;
using Xunit;

namespace PCN.Core.Tests;

public class NameLineTests
{
    [Fact]
    public void BothKeepTheirWidthWhenTheyFit()
    {
        Assert.Equal((120.0, 80.0), NameSplit.Of(400, 120, 80, 8));
        Assert.Equal((120.0, 80.0), NameSplit.Of(double.PositiveInfinity, 120, 80, 8));
    }

    [Fact]
    public void ALongNameLeavesTheDetailAThird()
    {
        // 308 wide less the gap leaves 300: the detail keeps 100, the name the rest.
        Assert.Equal((200.0, 100.0), NameSplit.Of(308, 500, 250, 8));
    }

    [Fact]
    public void AShortNameLeavesTheDetailTheRest()
    {
        Assert.Equal((60.0, 240.0), NameSplit.Of(308, 60, 400, 8));
    }

    [Fact]
    public void ANameAloneTakesAllTheWidth()
    {
        Assert.Equal((100.0, 0.0), NameSplit.Of(100, 300, 0, 8));
    }
}
