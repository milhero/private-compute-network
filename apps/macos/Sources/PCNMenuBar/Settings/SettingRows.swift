import PCNKit
import SwiftUI

/// One row of the settings: the label with an optional line of detail, the control on the right,
/// and below them why a change was not saved, or a short note after an action.
struct SettingRow<Control: View>: View {
    let title: String
    var detail: String?
    /// Device names are set in the monospaced face, as everywhere in the app.
    var mono = false
    var problem: String?
    var note: String?
    @ViewBuilder var control: Control

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            LabeledContent {
                control
            } label: {
                VStack(alignment: .leading, spacing: 2) {
                    Text(title)
                        .font(mono ? .system(.body, design: .monospaced) : .body)
                    if let detail {
                        Text(detail)
                            .font(.caption)
                            .foregroundStyle(.secondary)
                            .monospacedDigit()
                    }
                }
            }
            if let problem {
                Text(problem)
                    .font(.caption)
                    .foregroundStyle(Palette.failure)
                    .fixedSize(horizontal: false, vertical: true)
            } else if let note {
                Text(note)
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
        }
    }
}

/// A limit of this Mac on a slider in whole steps. It moves freely while dragged and goes to the
/// agent when let go; after the agent's answer, a refusal included, it shows the stored value.
struct AgentSlider: View {
    let title: String
    let range: ClosedRange<Int>
    /// The value the agent keeps.
    let stored: Int
    /// Changes whenever the agent answered; the slider then reads `stored` again.
    let revision: Int
    var problem: String?
    let detail: (Int) -> String
    let commit: (Int) -> Void
    @State private var draft: Double = 0

    var body: some View {
        SettingRow(title: title, detail: detail(value), problem: problem) {
            // Without a step the slider has no tick marks, which a range of a hundred gigabytes
            // would turn into a dashed line; the value is rounded to whole steps instead.
            Slider(value: $draft, in: bounds) { editing in
                if !editing, value != stored { commit(value) }
            }
            .frame(width: 220)
            .accessibilityLabel(title)
            .accessibilityValue(detail(value))
        }
        .onAppear { draft = Double(stored) }
        .onChange(of: revision) { draft = Double(stored) }
    }

    private var value: Int { Int(draft.rounded()) }

    /// A slider needs room to move; a range of one value still gets a step.
    private var bounds: ClosedRange<Double> {
        Double(range.lowerBound)...Double(max(range.upperBound, range.lowerBound + 1))
    }
}

/// The color of a device, a dot as it is drawn in the window.
struct ColorDot: View {
    let color: Color

    var body: some View {
        Circle().fill(color).frame(width: 10, height: 10)
    }
}

/// Where the app points to outside itself.
enum AppLinks {
    /// The documentation, next to the code it describes.
    static let help = URL(string: "https://github.com/milhero/private-compute-network/tree/main/docs")!

    /// The agent's log, as the install script sets it up: in the user's Logs folder.
    static var agentLog: URL {
        let library = FileManager.default.urls(for: .libraryDirectory, in: .userDomainMask).first
            ?? URL(fileURLWithPath: NSHomeDirectory()).appendingPathComponent("Library")
        return library.appendingPathComponent("Logs").appendingPathComponent("pcn-agent.log")
    }
}
