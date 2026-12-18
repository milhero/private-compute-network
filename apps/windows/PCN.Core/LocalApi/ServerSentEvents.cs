using System.Text;

namespace PCN.Core.LocalApi;

/// <summary>One dispatched server-sent event.</summary>
public sealed record SseMessage
{
    /// <summary>The <c>event:</c> field; "message" when the server sent none.</summary>
    public string Event { get; init; } = "message";
    /// <summary>All <c>data:</c> lines of the message, joined with newlines.</summary>
    public string Data { get; init; } = "";
    /// <summary>The last <c>id:</c> seen, if any.</summary>
    public string? Id { get; init; }
    /// <summary>A reconnect delay the server asked for with <c>retry:</c>.</summary>
    public TimeSpan? Retry { get; init; }
}

/// <summary>
/// Turns the lines of a <c>text/event-stream</c> into messages, following the WHATWG rules: an
/// empty line dispatches, lines starting with ":" are comments (the hub sends ": ping" as a
/// keep-alive), and one space after the colon is dropped.
/// </summary>
public sealed class SseParser
{
    private string eventName = "";
    private readonly List<string> dataLines = [];
    private string? lastId;
    private TimeSpan? retry;

    /// <summary>Feeds one line without its terminator. Returns a message when the line completes one.</summary>
    public SseMessage? Feed(string line)
    {
        if (line.Length == 0) return Dispatch();
        if (line[0] == ':') return null;

        string field, value;
        var colon = line.IndexOf(':');
        if (colon >= 0)
        {
            field = line[..colon];
            value = line[(colon + 1)..];
            if (value.StartsWith(' ')) value = value[1..];
        }
        else
        {
            field = line;
            value = "";
        }

        switch (field)
        {
            case "event":
                eventName = value;
                break;
            case "data":
                dataLines.Add(value);
                break;
            case "id":
                // An id containing NUL must be ignored.
                if (!value.Contains('\0')) lastId = value;
                break;
            case "retry":
                if (int.TryParse(value, System.Globalization.NumberStyles.None, System.Globalization.CultureInfo.InvariantCulture, out var ms))
                    retry = TimeSpan.FromMilliseconds(ms);
                break;
        }
        return null;
    }

    private SseMessage? Dispatch()
    {
        try
        {
            // A block without data lines is not dispatched (it may only have set id or retry).
            if (dataLines.Count == 0) return null;
            return new SseMessage
            {
                Event = eventName.Length == 0 ? "message" : eventName,
                Data = string.Join('\n', dataLines),
                Id = lastId,
                Retry = retry,
            };
        }
        finally
        {
            eventName = "";
            dataLines.Clear();
            retry = null;
        }
    }
}

/// <summary>
/// Splits a byte stream into lines on LF, CRLF or a lone CR, as SSE requires. Splitting only on
/// ASCII CR and LF never cuts a multi-byte UTF-8 character, and chunks may end anywhere.
/// </summary>
public sealed class LineSplitter
{
    private readonly List<byte> buffer = [];
    private bool lastWasCr;

    /// <summary>Feeds a chunk and returns every line it completes.</summary>
    public List<string> Feed(ReadOnlySpan<byte> chunk)
    {
        var lines = new List<string>();
        foreach (var b in chunk)
        {
            switch (b)
            {
                case (byte)'\n':
                    // The second half of CRLF: the line was already emitted at the CR.
                    if (lastWasCr) lastWasCr = false;
                    else lines.Add(Flush());
                    break;
                case (byte)'\r':
                    lastWasCr = true;
                    lines.Add(Flush());
                    break;
                default:
                    lastWasCr = false;
                    buffer.Add(b);
                    break;
            }
        }
        return lines;
    }

    private string Flush()
    {
        var line = Encoding.UTF8.GetString(System.Runtime.InteropServices.CollectionsMarshal.AsSpan(buffer));
        buffer.Clear();
        return line;
    }
}
