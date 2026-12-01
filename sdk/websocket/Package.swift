// swift-tools-version:5.9
// The platform/websocket package's Swift, for iOS and macOS: the Asuka CLI builds it
// with the apps that import the package (asuka platform generate).
import PackageDescription

let package = Package(
    name: "WebsocketNative",
    platforms: [.iOS("16.0"), .tvOS("17.0"), .macOS("11.0")],
    products: [.library(name: "WebsocketNative", targets: ["WebsocketNative"])],
    dependencies: [
        .package(url: "https://github.com/egoist/asuka", from: "0.1.0"),
    ],
    targets: [
        .target(name: "WebsocketNative", dependencies: [.product(name: "Asuka", package: "asuka")], path: "swift"),
    ]
)
