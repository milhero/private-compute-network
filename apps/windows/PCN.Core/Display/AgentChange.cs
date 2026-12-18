using PCN.Core.LocalApi;

namespace PCN.Core.Display;

/// <summary>
/// Sends a change made in a control to the agent. When the agent refuses it, the control is put
/// back while its own change events are ignored: putting it back must not send the old value,
/// which could be refused as well and flip the control back and forth without end.
/// </summary>
public sealed class AgentChange
{
    private int quiet;

    /// <summary>True while a control is being put back; its change handler should do nothing.</summary>
    public bool IsQuiet => quiet > 0;

    /// <summary>
    /// Sends the change; on a refusal puts the control back. <paramref name="done"/> gets the
    /// refusal, or null once the agent took the change. A change event raised while a control is
    /// put back sends nothing and calls nothing.
    /// </summary>
    public async Task SendAsync(Func<Task> send, Action putBack, Action<BackendException?> done)
    {
        if (IsQuiet) return;
        try
        {
            // No ConfigureAwait(false): the control is put back on the thread that owns it.
            await send();
        }
        catch (BackendException e)
        {
            Quietly(putBack);
            done(e);
            return;
        }
        done(null);
    }

    /// <summary>Changes a control without its change handler sending anything.</summary>
    public void Quietly(Action change)
    {
        quiet++;
        try
        {
            change();
        }
        finally
        {
            quiet--;
        }
    }
}
