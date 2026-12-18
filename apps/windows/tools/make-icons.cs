// Draws the tray icons and the app icon of PCN.Tray.
// Run from apps/windows:  dotnet run tools/make-icons.cs
// Writes PCN.Tray/Assets/AppIcon.ico, PCN.Tray/Assets/AppIcon.png and
// PCN.Tray/Assets/Tray/<state>-<light|dark>.ico. "light" and "dark" name the taskbar the icon
// sits on. Pass a folder as the first argument to write somewhere else, e.g. to look at a preview.
//
// The shapes are drawn on a 16 x 16 grid and rasterised with 8 x 8 samples per pixel, so the
// script needs nothing beyond the .NET SDK and gives the same result on every machine.

using System.Buffers.Binary;
using System.IO.Compression;

var assets = args.Length > 0 ? args[0] : Path.Combine("PCN.Tray", "Assets");
Directory.CreateDirectory(Path.Combine(assets, "Tray"));

// Small-icon sizes at 100 % to 400 % display scale.
int[] traySizes = [16, 20, 24, 32, 40, 48, 64];
var taskbars = new Dictionary<string, Rgba>
{
    ["light"] = new(0x1B, 0x1B, 0x1B, 0xFF),
    ["dark"] = new(0xFF, 0xFF, 0xFF, 0xFF),
};

foreach (var (state, shape) in Shapes.Tray)
{
    foreach (var (taskbar, color) in taskbars)
    {
        var frames = traySizes.Select(size => Raster.Draw(size, [new Layer(shape, color)])).ToList();
        var file = Path.Combine(assets, "Tray", $"{state}-{taskbar}.ico");
        File.WriteAllBytes(file, Ico.Write(frames));
        Console.WriteLine($"Wrote {file}");
    }
}

int[] appSizes = [16, 20, 24, 32, 40, 48, 64, 256];
var appFrames = appSizes.Select(AppIcon.Draw).ToList();
var appIcon = Path.Combine(assets, "AppIcon.ico");
File.WriteAllBytes(appIcon, Ico.Write(appFrames));
Console.WriteLine($"Wrote {appIcon}");
var appPng = Path.Combine(assets, "AppIcon.png");
File.WriteAllBytes(appPng, Png.Write(appFrames[^1]));
Console.WriteLine($"Wrote {appPng}");

readonly record struct Rgba(byte R, byte G, byte B, byte A);

readonly record struct Point(double X, double Y);

/// <summary>A filled region on the 16 x 16 grid.</summary>
interface IShape
{
    bool Contains(Point p);
}

sealed record Disk(Point Center, double Radius) : IShape
{
    public bool Contains(Point p) => Sq(p.X - Center.X) + Sq(p.Y - Center.Y) <= Radius * Radius;
    private static double Sq(double v) => v * v;
}

/// <summary>A line with round ends.</summary>
sealed record Stroke(Point From, Point To, double Width) : IShape
{
    public bool Contains(Point p)
    {
        double dx = To.X - From.X, dy = To.Y - From.Y;
        var t = Math.Clamp(((p.X - From.X) * dx + (p.Y - From.Y) * dy) / (dx * dx + dy * dy), 0, 1);
        double cx = From.X + t * dx - p.X, cy = From.Y + t * dy - p.Y;
        return cx * cx + cy * cy <= Width * Width / 4;
    }
}

/// <summary>A circle outline, optionally broken into dashes.</summary>
sealed record Ring(Point Center, double Radius, double Width, int Dashes = 0) : IShape
{
    public bool Contains(Point p)
    {
        double dx = p.X - Center.X, dy = p.Y - Center.Y;
        var distance = Math.Sqrt(dx * dx + dy * dy);
        if (Math.Abs(distance - Radius) > Width / 2) return false;
        if (Dashes == 0) return true;
        var turn = (Math.Atan2(dy, dx) / (2 * Math.PI) + 1.25) % 1;
        return turn * Dashes % 1 < 0.55;
    }
}

sealed record RoundedRect(double Left, double Top, double Right, double Bottom, double Radius) : IShape
{
    public bool Contains(Point p)
    {
        if (p.X < Left || p.X > Right || p.Y < Top || p.Y > Bottom) return false;
        var cx = Math.Clamp(p.X, Left + Radius, Right - Radius);
        var cy = Math.Clamp(p.Y, Top + Radius, Bottom - Radius);
        return (p.X - cx) * (p.X - cx) + (p.Y - cy) * (p.Y - cy) <= Radius * Radius;
    }
}

/// <summary>Parts drawn in order; a cut-out clears what was drawn before it.</summary>
sealed record Shape(params (IShape Part, bool Cut)[] Parts) : IShape
{
    public bool Contains(Point p)
    {
        var inside = false;
        foreach (var (part, cut) in Parts)
            if (part.Contains(p)) inside = !cut;
        return inside;
    }
}

sealed record Layer(IShape Shape, Rgba Color);

static class Shapes
{
    private static readonly Point[] Nodes = [new(8, 3.2), new(3.2, 12.4), new(12.8, 12.4)];

    private static IEnumerable<(IShape, bool)> Edges(double width) =>
        Nodes.Select((n, i) => ((IShape)new Stroke(n, Nodes[(i + 1) % Nodes.Length], width), false));

    /// <summary>Three connected nodes, open (waiting for work) or filled (computing).</summary>
    public static Shape Network(bool filled, double radius = 2.5) => new(
        [.. Edges(1.2), .. Nodes.SelectMany(n => filled
            ? new (IShape, bool)[] { (new Disk(n, radius), false) }
            : [(new Disk(n, radius), false), (new Disk(n, radius - 1.3), true)])]);

    public static readonly IReadOnlyDictionary<string, IShape> Tray = new Dictionary<string, IShape>
    {
        ["idle"] = Network(filled: false),
        ["computing"] = Network(filled: true),
        ["paused"] = new Shape(
            (new Ring(new(8, 8), 6.6, 1.4), false),
            (new RoundedRect(5.5, 4.9, 7.1, 11.1, 0.5), false),
            (new RoundedRect(8.9, 4.9, 10.5, 11.1, 0.5), false)),
        ["blocked"] = new Shape(
            (new Ring(new(8, 8), 6.6, 1.4), false),
            (new Stroke(new(4.9, 8), new(11.1, 8), 1.8), false)),
        ["hub-unreachable"] = new Shape(
            [.. Network(filled: true, radius: 2.2).Parts,
             (new Stroke(new(1.2, 1.2), new(14.8, 14.8), 3.6), true),
             (new Stroke(new(1.8, 1.8), new(14.2, 14.2), 1.4), false)]),
        ["agent-not-running"] = new Ring(new(8, 8), 6.4, 1.5, Dashes: 8),
    };
}

static class AppIcon
{
    private static readonly Rgba Accent = new(0x66, 0xAD, 0xFF, 0xFF);

    /// <summary>The network in blue on a dark rounded square, like the macOS app icon.</summary>
    public static Rgba[,] Draw(int size)
    {
        // Small sizes use more of the square, so the shape stays legible.
        var inset = size <= 24 ? 0.0 : size <= 48 ? 0.5 : 1.0;
        var tile = new RoundedRect(inset, inset, 16 - inset, 16 - inset, 3.4);
        var image = Raster.Draw(size, [new Layer(tile, new Rgba(0, 0, 0, 0xFF))], (x, y) =>
        {
            // A soft vertical gradient on the tile.
            var t = y / (double)size;
            return new Rgba(Mix(0x29, 0x0D, t), Mix(0x30, 0x10, t), Mix(0x45, 0x17, t), 0xFF);
        });
        var mark = new Shape([.. Scaled(Shapes.Network(filled: true), 0.62).Parts]);
        Raster.Paint(image, size, new Layer(mark, Accent));
        return image;
    }

    private static byte Mix(int a, int b, double t) => (byte)Math.Round(a + (b - a) * t);

    private static Shape Scaled(Shape shape, double factor) =>
        new((new Transformed(shape, factor), false));

    private sealed record Transformed(IShape Inner, double Factor) : IShape
    {
        public bool Contains(Point p) => Inner.Contains(new((p.X - 8) / Factor + 8, (p.Y - 8.4) / Factor + 8));
    }
}

static class Raster
{
    private const int Samples = 8;

    public static Rgba[,] Draw(int size, Layer[] layers, Func<int, int, Rgba>? fill = null)
    {
        var image = new Rgba[size, size];
        foreach (var layer in layers) Paint(image, size, layer, fill);
        return image;
    }

    /// <summary>Paints a layer over the image ("source over"), anti-aliased by supersampling.</summary>
    public static void Paint(Rgba[,] image, int size, Layer layer, Func<int, int, Rgba>? fill = null)
    {
        var scale = 16.0 / size;
        for (var y = 0; y < size; y++)
        for (var x = 0; x < size; x++)
        {
            var hits = 0;
            for (var sy = 0; sy < Samples; sy++)
            for (var sx = 0; sx < Samples; sx++)
            {
                var p = new Point((x + (sx + 0.5) / Samples) * scale, (y + (sy + 0.5) / Samples) * scale);
                if (layer.Shape.Contains(p)) hits++;
            }
            if (hits == 0) continue;
            var color = fill?.Invoke(x, y) ?? layer.Color;
            var coverage = hits / (double)(Samples * Samples) * color.A / 255.0;
            image[y, x] = Over(image[y, x], color, coverage);
        }
    }

    private static Rgba Over(Rgba below, Rgba color, double alpha)
    {
        var belowA = below.A / 255.0;
        var outA = alpha + belowA * (1 - alpha);
        if (outA <= 0) return default;
        byte Channel(byte top, byte bottom) =>
            (byte)Math.Round((top * alpha + bottom * belowA * (1 - alpha)) / outA);
        return new Rgba(Channel(color.R, below.R), Channel(color.G, below.G), Channel(color.B, below.B),
            (byte)Math.Round(outA * 255));
    }
}

static class Ico
{
    /// <summary>
    /// An .ico file with one frame per image: 32-bit bitmaps up to 64 px (read by every Windows
    /// API) and PNG for larger frames, as Windows expects for 256 px.
    /// </summary>
    public static byte[] Write(IReadOnlyList<Rgba[,]> frames)
    {
        var payloads = frames.Select(f => f.GetLength(0) > 64 ? Png.Write(f) : Dib(f)).ToList();
        using var output = new MemoryStream();
        using var writer = new BinaryWriter(output);
        writer.Write((ushort)0);
        writer.Write((ushort)1);
        writer.Write((ushort)frames.Count);
        var offset = 6 + 16 * frames.Count;
        for (var i = 0; i < frames.Count; i++)
        {
            var size = frames[i].GetLength(0);
            writer.Write((byte)(size >= 256 ? 0 : size));
            writer.Write((byte)(size >= 256 ? 0 : size));
            writer.Write((byte)0);
            writer.Write((byte)0);
            writer.Write((ushort)1);
            writer.Write((ushort)32);
            writer.Write(payloads[i].Length);
            writer.Write(offset);
            offset += payloads[i].Length;
        }
        foreach (var payload in payloads) writer.Write(payload);
        return output.ToArray();
    }

    private static byte[] Dib(Rgba[,] image)
    {
        var size = image.GetLength(0);
        var maskStride = (size + 31) / 32 * 4;
        using var output = new MemoryStream();
        using var writer = new BinaryWriter(output);
        writer.Write(40);
        writer.Write(size);
        writer.Write(size * 2);
        writer.Write((ushort)1);
        writer.Write((ushort)32);
        writer.Write(0);
        writer.Write(size * size * 4 + maskStride * size);
        writer.Write(0);
        writer.Write(0);
        writer.Write(0);
        writer.Write(0);
        for (var y = size - 1; y >= 0; y--)
        for (var x = 0; x < size; x++)
        {
            var c = image[y, x];
            writer.Write(c.B);
            writer.Write(c.G);
            writer.Write(c.R);
            writer.Write(c.A);
        }
        // The AND mask: transparent where alpha is zero (only used by very old code paths).
        for (var y = size - 1; y >= 0; y--)
        {
            var row = new byte[maskStride];
            for (var x = 0; x < size; x++)
                if (image[y, x].A == 0) row[x / 8] |= (byte)(0x80 >> (x % 8));
            writer.Write(row);
        }
        return output.ToArray();
    }
}

static class Png
{
    public static byte[] Write(Rgba[,] image)
    {
        var height = image.GetLength(0);
        var width = image.GetLength(1);
        var raw = new byte[height * (width * 4 + 1)];
        var i = 0;
        for (var y = 0; y < height; y++)
        {
            raw[i++] = 0;
            for (var x = 0; x < width; x++)
            {
                var c = image[y, x];
                raw[i++] = c.R;
                raw[i++] = c.G;
                raw[i++] = c.B;
                raw[i++] = c.A;
            }
        }

        using var compressed = new MemoryStream();
        using (var zlib = new ZLibStream(compressed, CompressionLevel.SmallestSize, leaveOpen: true))
            zlib.Write(raw);

        using var output = new MemoryStream();
        output.Write([0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A]);
        var header = new byte[13];
        BinaryPrimitives.WriteInt32BigEndian(header, width);
        BinaryPrimitives.WriteInt32BigEndian(header.AsSpan(4), height);
        header[8] = 8; // bits per channel
        header[9] = 6; // RGBA
        Chunk(output, "IHDR", header);
        Chunk(output, "IDAT", compressed.ToArray());
        Chunk(output, "IEND", []);
        return output.ToArray();
    }

    private static void Chunk(Stream output, string type, byte[] data)
    {
        Span<byte> number = stackalloc byte[4];
        BinaryPrimitives.WriteInt32BigEndian(number, data.Length);
        output.Write(number);
        var typeBytes = System.Text.Encoding.ASCII.GetBytes(type);
        output.Write(typeBytes);
        output.Write(data);
        BinaryPrimitives.WriteUInt32BigEndian(number, Crc([.. typeBytes, .. data]));
        output.Write(number);
    }

    private static uint Crc(byte[] bytes)
    {
        var crc = 0xFFFFFFFFu;
        foreach (var b in bytes)
        {
            crc ^= b;
            for (var k = 0; k < 8; k++) crc = (crc & 1) != 0 ? 0xEDB88320u ^ (crc >> 1) : crc >> 1;
        }
        return ~crc;
    }
}
