namespace PCN.Core.Display;

/// <summary>
/// Numbers the loads of one kind on a page. An answer that arrives after the answer to a newer
/// load is dropped: a quick switch from month to week must end on the week.
/// </summary>
public sealed class Latest
{
    private int current;

    /// <summary>Starts a load and returns its ticket.</summary>
    public int Next() => Interlocked.Increment(ref current);

    /// <summary>Whether no load was started after the one with this ticket.</summary>
    public bool IsCurrent(int ticket) => Volatile.Read(ref current) == ticket;
}
