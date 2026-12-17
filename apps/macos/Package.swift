// swift-tools-version: 6.2
import PackageDescription

let package = Package(
    name: "PCNMenuBar",
    defaultLocalization: "en",
    platforms: [.macOS(.v26)],
    products: [
        .executable(name: "PCNMenuBar", targets: ["PCNMenuBar"]),
    ],
    targets: [
        // Everything that can be tested without a UI: wire types, the local API
        // client, the live event stream, the mock network and the app state.
        .target(name: "PCNKit"),
        // The SwiftUI menu bar app. Localised strings and the bundle are added by build.sh.
        .executableTarget(name: "PCNMenuBar", dependencies: ["PCNKit"]),
        .testTarget(name: "PCNKitTests", dependencies: ["PCNKit"]),
    ],
    swiftLanguageModes: [.v6]
)
