using System.Text;

namespace PCN.Core.Display;

/// <summary>
/// Collects a log as it arrives and keeps only its end, cut at the start of a line where it can
/// be. The pane takes the text a few times a second rather than once per piece, so a long log
/// that arrives in thousands of pieces is drawn a few times, not thousands.
/// </summary>
public sealed class LogBuffer(int limit)
{
    private readonly StringBuilder text = new();
    private bool changed;

    public bool IsEmpty => text.Length == 0;

    public void Append(string piece)
    {
        if (piece.Length == 0) return;
        text.Append(piece);
        changed = true;
        // Trimmed now and then while pieces come in; Take trims to the limit.
        if (text.Length > 2 * limit) Trim();
    }

    /// <summary>The text to draw, or null when nothing arrived since the last call.</summary>
    public string? Take()
    {
        if (!changed) return null;
        changed = false;
        Trim();
        return text.ToString();
    }

    public void Clear()
    {
        text.Clear();
        changed = false;
    }

    private void Trim()
    {
        if (text.Length <= limit) return;
        var start = text.Length - limit;
        // Keep whole lines: begin after the first line break at or past the cut.
        for (var i = start; i < text.Length; i++)
        {
            if (text[i - 1] != '\n') continue;
            start = i;
            break;
        }
        text.Remove(0, start);
    }
}
