// Generated from apps/design/tokens.json by apps/design/cmd/tokens. Do not edit; run make tokens.

namespace PCN.Core.Design;

public static class Tokens
{
    public static readonly IReadOnlyList<string> AccentNames = ["blue", "purple", "pink", "red", "orange", "yellow", "green", "graphite"];
    public static readonly IReadOnlyList<string> DeviceNames = ["blue", "purple", "teal", "green", "orange", "pink", "indigo", "yellow"];

    public static class Light
    {
        public const uint Background = 0xFFFFFFFF;
        public const uint Sidebar = 0xFFF2F2F5;
        public const uint Card = 0xFFF5F5F7;
        public const uint Selection = 0xFFE8E8ED;
        public const uint Hover = 0xFFEDEDF2;
        public const uint Line = 0xFFE5E5EA;
        public const uint Text = 0xFF1D1D1F;
        public const uint TextSecondary = 0xFF6E6E73;
        public const uint TextTertiary = 0xFF8E8E93;
        public const uint Success = 0xFF34C759;
        public const uint Failure = 0xFFFF3B30;
        public const uint Waiting = 0xFFFF9500;
        public const uint Paused = 0xFF8E8E93;

        public static readonly IReadOnlyDictionary<string, uint> Accents = new Dictionary<string, uint>
        {
            ["blue"] = 0xFF007AFF,
            ["purple"] = 0xFFAF52DE,
            ["pink"] = 0xFFFF2D55,
            ["red"] = 0xFFFF3B30,
            ["orange"] = 0xFFFF9500,
            ["yellow"] = 0xFFFFCC00,
            ["green"] = 0xFF34C759,
            ["graphite"] = 0xFF8E8E93,
        };

        public static readonly IReadOnlyDictionary<string, uint> Devices = new Dictionary<string, uint>
        {
            ["blue"] = 0xFF007AFF,
            ["purple"] = 0xFFAF52DE,
            ["teal"] = 0xFF30B0C7,
            ["green"] = 0xFF34C759,
            ["orange"] = 0xFFFF9500,
            ["pink"] = 0xFFFF2D55,
            ["indigo"] = 0xFF5856D6,
            ["yellow"] = 0xFFFFCC00,
        };
    }

    public static class Dark
    {
        public const uint Background = 0xFF1C1C1E;
        public const uint Sidebar = 0xFF232325;
        public const uint Card = 0xFF2C2C2E;
        public const uint Selection = 0xFF3A3A3C;
        public const uint Hover = 0xFF313133;
        public const uint Line = 0xFF38383A;
        public const uint Text = 0xFFF5F5F7;
        public const uint TextSecondary = 0xFFA1A1A6;
        public const uint TextTertiary = 0xFF6E6E73;
        public const uint Success = 0xFF30D158;
        public const uint Failure = 0xFFFF453A;
        public const uint Waiting = 0xFFFF9F0A;
        public const uint Paused = 0xFF98989D;

        public static readonly IReadOnlyDictionary<string, uint> Accents = new Dictionary<string, uint>
        {
            ["blue"] = 0xFF0A84FF,
            ["purple"] = 0xFFBF5AF2,
            ["pink"] = 0xFFFF375F,
            ["red"] = 0xFFFF453A,
            ["orange"] = 0xFFFF9F0A,
            ["yellow"] = 0xFFFFD60A,
            ["green"] = 0xFF30D158,
            ["graphite"] = 0xFF98989D,
        };

        public static readonly IReadOnlyDictionary<string, uint> Devices = new Dictionary<string, uint>
        {
            ["blue"] = 0xFF0A84FF,
            ["purple"] = 0xFFBF5AF2,
            ["teal"] = 0xFF40C8E0,
            ["green"] = 0xFF30D158,
            ["orange"] = 0xFFFF9F0A,
            ["pink"] = 0xFFFF375F,
            ["indigo"] = 0xFF5E5CE6,
            ["yellow"] = 0xFFFFD60A,
        };
    }

    public static class Radius
    {
        public const double Card = 12;
        public const double Control = 8;
    }

    public static class Space
    {
        public const double Tiny = 4;
        public const double Small = 8;
        public const double Medium = 12;
        public const double Large = 16;
        public const double Huge = 24;
    }

    public static class FontSize
    {
        public const double Caption = 11;
        public const double Body = 13;
        public const double Subtitle = 15;
        public const double Title = 20;
        public const double Display = 28;
    }

    public static class FontScale
    {
        public const double Small = 0.9;
        public const double Normal = 1;
        public const double Large = 1.15;
    }
}
