import PCNKit
import SwiftUI

/// The app's window. Until its pages exist it shows what the menu bar view shows.
struct MainWindow: View {
    var body: some View {
        ScrollView {
            MenuContentView(isMock: AppLaunch.isMock)
                .frame(maxWidth: .infinity)
        }
        .frame(minWidth: 960, minHeight: 640)
    }
}
