// Generated from apps/design/tokens.json by apps/design/cmd/tokens. Do not edit; run make tokens.

public enum Tokens {
    public static let accentNames = ["blue", "purple", "pink", "red", "orange", "yellow", "green", "graphite"]
    public static let deviceNames = ["blue", "purple", "teal", "green", "orange", "pink", "indigo", "yellow"]

    public enum Light {
        public static let background: UInt32 = 0xFFFFFFFF
        public static let sidebar: UInt32 = 0xFFF2F2F5
        public static let card: UInt32 = 0xFFF5F5F7
        public static let selection: UInt32 = 0xFFE8E8ED
        public static let hover: UInt32 = 0xFFEDEDF2
        public static let line: UInt32 = 0xFFE5E5EA
        public static let text: UInt32 = 0xFF1D1D1F
        public static let textSecondary: UInt32 = 0xFF6E6E73
        public static let textTertiary: UInt32 = 0xFF8E8E93
        public static let success: UInt32 = 0xFF34C759
        public static let failure: UInt32 = 0xFFFF3B30
        public static let waiting: UInt32 = 0xFFFF9500
        public static let paused: UInt32 = 0xFF8E8E93

        public static let accents: [String: UInt32] = [
            "blue": 0xFF007AFF,
            "purple": 0xFFAF52DE,
            "pink": 0xFFFF2D55,
            "red": 0xFFFF3B30,
            "orange": 0xFFFF9500,
            "yellow": 0xFFFFCC00,
            "green": 0xFF34C759,
            "graphite": 0xFF8E8E93,
        ]

        public static let devices: [String: UInt32] = [
            "blue": 0xFF007AFF,
            "purple": 0xFFAF52DE,
            "teal": 0xFF30B0C7,
            "green": 0xFF34C759,
            "orange": 0xFFFF9500,
            "pink": 0xFFFF2D55,
            "indigo": 0xFF5856D6,
            "yellow": 0xFFFFCC00,
        ]
    }

    public enum Dark {
        public static let background: UInt32 = 0xFF1C1C1E
        public static let sidebar: UInt32 = 0xFF232325
        public static let card: UInt32 = 0xFF2C2C2E
        public static let selection: UInt32 = 0xFF3A3A3C
        public static let hover: UInt32 = 0xFF313133
        public static let line: UInt32 = 0xFF38383A
        public static let text: UInt32 = 0xFFF5F5F7
        public static let textSecondary: UInt32 = 0xFFA1A1A6
        public static let textTertiary: UInt32 = 0xFF6E6E73
        public static let success: UInt32 = 0xFF30D158
        public static let failure: UInt32 = 0xFFFF453A
        public static let waiting: UInt32 = 0xFFFF9F0A
        public static let paused: UInt32 = 0xFF98989D

        public static let accents: [String: UInt32] = [
            "blue": 0xFF0A84FF,
            "purple": 0xFFBF5AF2,
            "pink": 0xFFFF375F,
            "red": 0xFFFF453A,
            "orange": 0xFFFF9F0A,
            "yellow": 0xFFFFD60A,
            "green": 0xFF30D158,
            "graphite": 0xFF98989D,
        ]

        public static let devices: [String: UInt32] = [
            "blue": 0xFF0A84FF,
            "purple": 0xFFBF5AF2,
            "teal": 0xFF40C8E0,
            "green": 0xFF30D158,
            "orange": 0xFFFF9F0A,
            "pink": 0xFFFF375F,
            "indigo": 0xFF5E5CE6,
            "yellow": 0xFFFFD60A,
        ]
    }

    public enum Radius {
        public static let card: Double = 12
        public static let control: Double = 8
    }

    public enum Space {
        public static let tiny: Double = 4
        public static let small: Double = 8
        public static let medium: Double = 12
        public static let large: Double = 16
        public static let huge: Double = 24
    }

    public enum FontSize {
        public static let caption: Double = 11
        public static let body: Double = 13
        public static let subtitle: Double = 15
        public static let title: Double = 20
        public static let display: Double = 28
    }

    public enum FontScale {
        public static let small: Double = 0.9
        public static let normal: Double = 1
        public static let large: Double = 1.15
    }
}
