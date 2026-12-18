import Foundation
import PCNKit

/// Number and time formats used across the window. All of them follow the
/// system locale, so German users get "30 Min." and "43 %".
enum Format {
    /// A running clock: "4:12" or "1:04:12".
    static func clock(_ seconds: TimeInterval) -> String {
        let duration = Duration.seconds(Int(seconds.rounded(.down)))
        return seconds >= 3600
            ? duration.formatted(.time(pattern: .hourMinuteSecond))
            : duration.formatted(.time(pattern: .minuteSecond))
    }

    /// A length such as a timeout: "30 min" or "1 hr, 30 min".
    static func length(_ seconds: TimeInterval) -> String {
        let allowed: Set<Duration.UnitsFormatStyle.Unit> = seconds < 60 ? [.seconds] : [.hours, .minutes]
        return Duration.seconds(seconds).formatted(.units(allowed: allowed, width: .abbreviated, maximumUnitCount: 2))
    }

    /// Whole minutes, rounded up and at least one: "18 min" or "1 hr, 5 min".
    static func minutes(_ seconds: TimeInterval) -> String {
        length(max(1, (seconds / 60).rounded(.up)) * 60)
    }

    /// When a job would be done on the devices:
    /// "desktop-pc 18 min (waits 9 min) · vps 25 min · not on macbook-pro".
    static func outlook(_ outlook: Job.Outlook) -> String {
        var parts = outlook.options.map { estimate in
            var text = estimate.device + " " + minutes(estimate.finish ?? 0)
            if let wake = estimate.wake, wake > 0 {
                text += " " + String(localized: "(wakes up)")
            } else if estimate.busy, let wait = estimate.wait, wait > 0 {
                text += " " + String(localized: "(waits \(minutes(wait)))")
            }
            return text
        }
        if !outlook.unavailable.isEmpty {
            let names = outlook.unavailable.map(\.device).joined(separator: ", ")
            parts.append(String(localized: "not on \(names)"))
        }
        let text = parts.joined(separator: " · ")
        return outlook.elsewhere ? String(localized: "elsewhere: \(text)") : text
    }

    /// Why the devices that cannot take a job cannot, one per line.
    static func unavailableReasons(_ outlook: Job.Outlook) -> String {
        outlook.unavailable.map { "\($0.device): \(reason($0.reason ?? ""))" }.joined(separator: "\n")
    }

    /// A short, rough span: "45 sec" or "2 min".
    static func span(_ seconds: TimeInterval) -> String {
        Duration.seconds(max(0, seconds))
            .formatted(.units(allowed: [.hours, .minutes, .seconds], width: .abbreviated, maximumUnitCount: 1))
    }

    static func percent(_ value: Double) -> String {
        (value / 100).formatted(.percent.precision(.fractionLength(0)))
    }

    static func ago(_ date: Date) -> String {
        date.formatted(.relative(presentation: .named, unitsStyle: .abbreviated))
    }

    static func bytes(_ count: ByteCount) -> String {
        count.bytes.formatted(.byteCount(style: .memory))
    }

    /// Reasons come from the agent as lowercase English ("on battery"). Known
    /// ones are translated through the string catalog; others are shown as sent.
    static func reason(_ text: String) -> String {
        let localized = String(localized: String.LocalizationValue(text))
        return localized.prefix(1).uppercased() + localized.dropFirst()
    }
}
