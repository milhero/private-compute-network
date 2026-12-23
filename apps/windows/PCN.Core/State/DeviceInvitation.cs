using System.Text.RegularExpressions;
using PCN.Core.LocalApi;
using PCN.Core.Models;

namespace PCN.Core.State;

public enum InviteStep
{
    Purpose,
    /// <summary>The invitation is made; its code goes to the new device.</summary>
    Code,
    /// <summary>The new device waits and shows a number.</summary>
    Number,
    Done,
    Expired,
    /// <summary>Too many wrong numbers.</summary>
    Refused,
}

/// <summary>
/// Lets one new device in, step by step: what it is for, the command to run on it, the number it
/// shows. The view calls <see cref="LookAsync"/> about once a second while it is open, and
/// <see cref="CloseAsync"/> at the end. Everything runs on the thread that calls.
/// </summary>
public sealed partial class DeviceInvitation(IDeviceAdmin admin, string? hub)
{
    private bool closed;

    /// <summary>Something the view shows has changed.</summary>
    public event Action? Changed;

    public InviteStep Step { get; private set; }
    public Invitation? Invitation { get; private set; }
    /// <summary>A request that changes something is on its way.</summary>
    public bool Busy { get; private set; }
    /// <summary>The last number was not the one the device shows.</summary>
    public bool Wrong { get; private set; }
    public BackendException? Problem { get; private set; }
    public DevicePurpose Purpose { get; set; }
    /// <summary>The new device may add and remove devices, too.</summary>
    public bool Managing { get; set; }

    /// <summary>What to run on the new device, or the code alone where a program asks for it.</summary>
    public string? Command =>
        Step != InviteStep.Code || Invitation?.Code is not { } code ? null
        : Purpose == DevicePurpose.HomeAssistant ? code
        : $"pcn setup {code}" + (Address is null ? "" : $" --hub {Address}");

    /// <summary>The hub's address when a new device does not find it alone.</summary>
    public string? Address => hub is null || IsFoundByName(hub) ? null : hub;

    private bool Waiting => Step is InviteStep.Code or InviteStep.Number;

    /// <summary>Makes an invitation, also a new one after the last has ended.</summary>
    public async Task StartAsync()
    {
        if (Busy || Step is not (InviteStep.Purpose or InviteStep.Expired or InviteStep.Refused)) return;
        await Send(async () =>
        {
            Invitation = await admin.InviteAsync(Purpose.Roles(Managing));
            Step = InviteStep.Code;
            // Closed while the hub was answering: nobody could use this one.
            if (closed) await Withdraw(Invitation.Id);
        });
    }

    /// <summary>Asks the hub how far the new device is.</summary>
    public async Task LookAsync()
    {
        if (Busy || !Waiting || Invitation?.Id is not { } id) return;
        Invitation? seen = null;
        try
        {
            seen = await admin.GetInvitationAsync(id);
        }
        catch (BackendException e) when (e.Code == "not_found")
        {
        }
        catch (BackendException)
        {
            // The hub or the agent is away for a moment; the next look asks again.
            return;
        }
        // The number may have been sent, or the dialog closed, in the meantime.
        if (Busy || !Waiting || Invitation?.Id != id) return;
        if (seen is null) Step = InviteStep.Expired;
        else Show(seen);
        Changed?.Invoke();
    }

    public async Task ConfirmAsync(string text)
    {
        if (Busy || Step != InviteStep.Number || Invitation?.Id is not { } id || Number(text) is not { } number) return;
        await Send(async () =>
        {
            try
            {
                Invitation = await admin.ConfirmInvitationAsync(id, number);
                Step = InviteStep.Done;
            }
            catch (BackendException e) when (e.Code == "wrong_number")
            {
                Wrong = true;
                // The answer does not say how many tries are left.
                try
                {
                    Show(await admin.GetInvitationAsync(id));
                }
                catch (BackendException)
                {
                    // The next look finds out.
                }
            }
            catch (BackendException e) when (e.Code == "not_found")
            {
                Step = InviteStep.Expired;
            }
        });
    }

    /// <summary>Call when the dialog closes: an invitation nobody waits for any more is withdrawn.</summary>
    public async Task CloseAsync()
    {
        closed = true;
        if (Waiting && Invitation is { } open) await Withdraw(open.Id);
    }

    /// <summary>The six digits in what was typed; null while it is not a number yet.</summary>
    public static string? Number(string text)
    {
        var digits = string.Concat(text.Where(c => !char.IsWhiteSpace(c)));
        return digits.Length == 6 && digits.All(char.IsAsciiDigit) ? digits : null;
    }

    /// <summary>Whether a new device on the same network finds the hub alone, by a name like pcn-1a2b3c4d.local.</summary>
    public static bool IsFoundByName(string hub) =>
        Uri.TryCreate(hub, UriKind.Absolute, out var uri) && HubName().IsMatch(uri.Host);

    [GeneratedRegex(@"^pcn-[0-9a-f]{8}\.local\.?$", RegexOptions.CultureInvariant | RegexOptions.IgnoreCase)]
    private static partial Regex HubName();

    private void Show(Invitation seen)
    {
        switch (seen.State)
        {
            case InvitationState.Answered:
                (Step, Invitation) = (InviteStep.Number, seen);
                break;
            case InvitationState.Confirmed: // somebody typed the number elsewhere
                (Step, Invitation) = (InviteStep.Done, seen);
                break;
            case InvitationState.Refused:
                Step = InviteStep.Refused;
                break;
            // Open keeps the code, which only the first answer has.
        }
    }

    private async Task Withdraw(string id)
    {
        try
        {
            await admin.WithdrawInvitationAsync(id);
        }
        catch (BackendException)
        {
            // It ends by itself after a few minutes.
        }
    }

    private async Task Send(Func<Task> request)
    {
        (Busy, Wrong, Problem) = (true, false, null);
        Changed?.Invoke();
        try
        {
            await request();
        }
        catch (BackendException e)
        {
            Problem = e;
        }
        finally
        {
            Busy = false;
            Changed?.Invoke();
        }
    }
}
