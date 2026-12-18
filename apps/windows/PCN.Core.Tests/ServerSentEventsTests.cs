using System.Text;
using PCN.Core.LocalApi;

namespace PCN.Core.Tests;

public class ServerSentEventsTests
{
    private static List<SseMessage> ParseAll(string text, int chunkSize = int.MaxValue)
    {
        var splitter = new LineSplitter();
        var parser = new SseParser();
        var messages = new List<SseMessage>();
        var bytes = Encoding.UTF8.GetBytes(text);
        for (var i = 0; i < bytes.Length; i += chunkSize)
        {
            var chunk = bytes.AsSpan(i, Math.Min(chunkSize, bytes.Length - i));
            foreach (var line in splitter.Feed(chunk))
            {
                if (parser.Feed(line) is { } message) messages.Add(message);
            }
        }
        return messages;
    }

    [Fact]
    public void Parser_JoinsDataLinesAndSkipsComments()
    {
        var messages = ParseAll(": hello\n\nevent: job.updated\ndata: {\"a\":\ndata: 1}\nid: 7\n\n: ping\n\n");
        var message = Assert.Single(messages);
        Assert.Equal("job.updated", message.Event);
        Assert.Equal("{\"a\":\n1}", message.Data);
        Assert.Equal("7", message.Id);
    }

    [Fact]
    public void Parser_DefaultsTheEventNameAndResetsItAfterDispatch()
    {
        var messages = ParseAll("event: first\ndata: 1\n\ndata: 2\n\n");
        Assert.Equal(["first", "message"], messages.Select(m => m.Event));
    }

    [Fact]
    public void Parser_FollowsTheFieldRules()
    {
        var messages = ParseAll("data:no space\n\ndata:  two spaces\n\ndata\n\nretry: 2500\ndata: x\n\nid: a\0b\ndata: y\n\n");
        Assert.Equal(["no space", " two spaces", "", "x", "y"], messages.Select(m => m.Data));
        Assert.Equal(TimeSpan.FromMilliseconds(2500), messages[3].Retry);
        Assert.Null(messages[4].Id); // an id with NUL is ignored
    }

    [Fact]
    public void Parser_DoesNotDispatchBlocksWithoutData()
    {
        Assert.Empty(ParseAll("event: lonely\n\nid: 1\n\n"));
        // An unfinished message at the end of the stream is dropped.
        Assert.Empty(ParseAll("data: half"));
    }

    [Theory]
    [InlineData(1)]
    [InlineData(2)]
    [InlineData(7)]
    [InlineData(4096)]
    public void Splitter_HandlesEveryLineEndAcrossChunks(int chunkSize)
    {
        var messages = ParseAll("data: crlf\r\n\r\ndata: cr\r\rdata: lf\n\ndata: grüße ✓\n\n", chunkSize);
        Assert.Equal(["crlf", "cr", "lf", "grüße ✓"], messages.Select(m => m.Data));
    }

    [Fact]
    public void Fixture_StreamFromTheHub()
    {
        var messages = ParseAll(Fixture.Text("events.txt"), chunkSize: 13);
        Assert.Equal(["device.updated", "job.updated", "something.new", "message"], messages.Select(m => m.Event));
        Assert.Contains("\"workstation\"", messages[0].Data);
    }
}
