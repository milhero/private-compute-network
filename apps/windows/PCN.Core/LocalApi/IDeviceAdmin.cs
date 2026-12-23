using PCN.Core.Models;

namespace PCN.Core.LocalApi;

/// <summary>
/// Adds devices to the network and removes them. All but the list need the role admin. Failures
/// are thrown as <see cref="BackendException"/>.
/// </summary>
public interface IDeviceAdmin
{
    /// <summary>Every member of the network, also those that only send jobs.</summary>
    Task<IReadOnlyList<Device>> GetDevicesAsync(CancellationToken cancellationToken = default);

    /// <summary>Invites one new device; the answer has the code to type on it.</summary>
    Task<Invitation> InviteAsync(IReadOnlyList<string> roles, CancellationToken cancellationToken = default);
    Task<Invitation> GetInvitationAsync(string id, CancellationToken cancellationToken = default);

    /// <summary>Lets the device in that shows this number; throws with code <c>wrong_number</c> for another one.</summary>
    Task<Invitation> ConfirmInvitationAsync(string id, string number, CancellationToken cancellationToken = default);
    Task WithdrawInvitationAsync(string id, CancellationToken cancellationToken = default);

    /// <summary>Takes a device out of the network; its certificate stops working at once.</summary>
    Task RemoveDeviceAsync(string device, CancellationToken cancellationToken = default);
}
