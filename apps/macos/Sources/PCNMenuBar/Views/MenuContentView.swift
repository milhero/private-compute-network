import PCNKit
import SwiftUI

/// The window that opens from the menu bar icon.
struct MenuContentView: View {
    @Environment(NetworkModel.self) private var model
    let isMock: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HeaderView(isMock: isMock)

            if model.connection == .connected {
                GroupDivider()
                Group {
                    DevicesSection()
                    JobsSection()
                }
                // Without the hub the lists are a last known state; dimming says so without words.
                .opacity(model.hubReachable ? 1 : 0.5)
                .padding(.bottom, 4)
                GroupDivider()
                ControlsSection()
            }

            GroupDivider()
            FooterView()
        }
        .frame(width: Metrics.width)
        .animation(.snappy(duration: 0.25), value: model.connection)
        .animation(.snappy(duration: 0.25), value: model.hubReachable)
    }
}
