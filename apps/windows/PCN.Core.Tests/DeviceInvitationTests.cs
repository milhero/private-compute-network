using PCN.Core.LocalApi;
using PCN.Core.Models;
using PCN.Core.State;

namespace PCN.Core.Tests;

public class DeviceInvitationTests
{
    /// <summary>A hub with one invitation, answered when the test says so.</summary>
    private sealed class Hub : IDeviceAdmin
    {
        public Invitation? Current { get; set; }
        public BackendException? Failure { get; set; }
        public IReadOnlyList<string> Roles { get; private set; } = [];
        public List<string> Withdrawn { get; } = [];

        public static BackendException Refusal(int status, string code) =>
            BackendException.FromStatus(status, System.Text.Encoding.UTF8.GetBytes($$"""{"code":"{{code}}","message":"no"}"""));

        public void Answer() => Current = Current! with { State = InvitationState.Answered, Device = "air", System = "macOS" };

        public Task<IReadOnlyList<Device>> GetDevicesAsync(CancellationToken cancellationToken = default) => Task.FromResult<IReadOnlyList<Device>>([]);
        public Task RemoveDeviceAsync(string device, CancellationToken cancellationToken = default) => Task.CompletedTask;

        public async Task<Invitation> InviteAsync(IReadOnlyList<string> roles, CancellationToken cancellationToken = default)
        {
            await Task.Yield();
            if (Failure is not null) throw Failure;
            Roles = roles;
            return Current = new Invitation { Id = "i1", Code = "U43A-E37M-YF3U-IAM5", TriesLeft = 3 };
        }

        public async Task<Invitation> GetInvitationAsync(string id, CancellationToken cancellationToken = default)
        {
            await Task.Yield();
            if (Failure is not null) throw Failure;
            return (Current ?? throw Refusal(404, "not_found")) with { Code = null };
        }

        public async Task<Invitation> ConfirmInvitationAsync(string id, string number, CancellationToken cancellationToken = default)
        {
            await Task.Yield();
            if (Failure is not null) throw Failure;
            var seen = Current ?? throw Refusal(404, "not_found");
            if (number == "123456") return Current = seen with { State = InvitationState.Confirmed };
            Current = seen with { TriesLeft = seen.TriesLeft - 1, State = seen.TriesLeft == 1 ? InvitationState.Refused : seen.State };
            throw Refusal(409, "wrong_number");
        }

        public Task WithdrawInvitationAsync(string id, CancellationToken cancellationToken = default)
        {
            Withdrawn.Add(id);
            return Task.CompletedTask;
        }
    }

    private readonly Hub hub = new();

    private DeviceInvitation Invitation(string address = "https://pcn-1a2b3c4d.local:7443") => new(hub, address);

    [Fact]
    public async Task ADeviceIsLetInByItsNumber()
    {
        var invitation = Invitation();
        var changes = 0;
        invitation.Changed += () => changes++;
        invitation.Managing = true;
        await invitation.StartAsync();
        Assert.Equal(["agent", "client", "admin"], hub.Roles);
        Assert.Equal("pcn-agent join U43A-E37M-YF3U-IAM5", invitation.Command);

        // Looking again keeps the code, which only the first answer has.
        await invitation.LookAsync();
        Assert.NotNull(invitation.Command);

        hub.Answer();
        await invitation.LookAsync();
        Assert.Equal((InviteStep.Number, "air"), (invitation.Step, invitation.Invitation?.Device));

        await invitation.ConfirmAsync("123 456");
        Assert.Equal(InviteStep.Done, invitation.Step);
        await invitation.CloseAsync();
        Assert.Empty(hub.Withdrawn);
        Assert.Equal(6, changes);
    }

    [Fact]
    public async Task ThreeWrongNumbersEndTheInvitation()
    {
        var invitation = Invitation();
        await invitation.StartAsync();
        hub.Answer();
        await invitation.LookAsync();
        foreach (var left in new[] { 2, 1 })
        {
            await invitation.ConfirmAsync("000000");
            Assert.Equal((true, InviteStep.Number, left), (invitation.Wrong, invitation.Step, invitation.Invitation!.TriesLeft));
        }
        await invitation.ConfirmAsync("000000");
        Assert.Equal(InviteStep.Refused, invitation.Step);
        await invitation.StartAsync();
        Assert.False(invitation.Wrong);
        Assert.NotNull(invitation.Command);
    }

    [Fact]
    public async Task AHubThatIsAwayForAMomentChangesNothing()
    {
        var invitation = Invitation();
        await invitation.StartAsync();
        hub.Failure = Hub.Refusal(502, "hub_unreachable");
        await invitation.LookAsync();
        Assert.NotNull(invitation.Command);
        (hub.Failure, hub.Current) = (null, null);
        await invitation.LookAsync();
        Assert.Equal(InviteStep.Expired, invitation.Step);
    }

    [Fact]
    public async Task ARefusalIsShownAndCanBeTriedAgain()
    {
        var invitation = Invitation();
        hub.Failure = Hub.Refusal(403, "forbidden");
        await invitation.StartAsync();
        Assert.Equal((InviteStep.Purpose, "forbidden", false), (invitation.Step, invitation.Problem?.Code, invitation.Busy));
        hub.Failure = null;
        await invitation.StartAsync();
        Assert.Null(invitation.Problem);
        Assert.NotNull(invitation.Command);
    }

    [Fact]
    public async Task ClosingWithdrawsAnOpenInvitation()
    {
        var open = Invitation();
        await open.StartAsync();
        await open.CloseAsync();
        Assert.Equal(["i1"], hub.Withdrawn);
        // Closed before the hub had answered the request.
        var early = Invitation();
        var request = early.StartAsync();
        await early.CloseAsync();
        await request;
        Assert.Equal(["i1", "i1"], hub.Withdrawn);
    }

    [Fact]
    public async Task TheCommandNamesAHubThatIsNotFoundByName()
    {
        var invitation = Invitation("https://10.0.0.1:7443");
        invitation.Purpose = DevicePurpose.Send;
        await invitation.StartAsync();
        Assert.Equal("pcn join U43A-E37M-YF3U-IAM5 --hub https://10.0.0.1:7443", invitation.Command);
        foreach (var other in new[] { "https://pcn-1a2b3c4d.local.example.org:7443", "https://pcn-xyz.local", "nonsense" })
            Assert.False(DeviceInvitation.IsFoundByName(other));
    }

    [Fact]
    public async Task HomeAssistantGetsTheCodeAlone()
    {
        var invitation = Invitation("https://10.0.0.1:7443");
        invitation.Purpose = DevicePurpose.HomeAssistant;
        await invitation.StartAsync();
        Assert.Equal("U43A-E37M-YF3U-IAM5", invitation.Command);
        Assert.Equal("https://10.0.0.1:7443", invitation.Address);
    }

    [Fact]
    public void OnlyComputersToWorkOnMayManage()
    {
        Assert.Equal(["agent"], DevicePurpose.Run.Roles(managing: true));
        Assert.Equal(["agent", "operator"], DevicePurpose.RunApp.Roles(managing: true));
        Assert.Equal(["client", "admin"], DevicePurpose.Send.Roles(managing: true));
        Assert.Equal(["agent", "client"], DevicePurpose.Both.Roles(managing: false));
        Assert.Equal(["observer"], DevicePurpose.HomeAssistant.Roles(managing: true));
    }

    [Theory]
    [InlineData(" 012 345 ", "012345")]
    [InlineData("", null)]
    [InlineData("12345", null)]
    [InlineData("1234567", null)]
    [InlineData("12345a", null)]
    [InlineData("١٢٣٤٥٦", null)]
    public void ANumberHasSixDigits(string typed, string? number) => Assert.Equal(number, DeviceInvitation.Number(typed));
}
