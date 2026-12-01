// swift-tools-version:5.9
// The platform/dialog package's Swift, for iOS and macOS: the Asuka CLI builds it
// with the apps that import the package (asuka platform generate).
import PackageDescription

let package = Package(
    name: "DialogNative",
    platforms: [.iOS("16.0"), .macOS("11.0")],
    products: [.library(name: "DialogNative", targets: ["DialogNative"])],
    dependencies: [
        .package(url: "https://github.com/egoist/asuka", from: "0.1.0"),
    ],
    targets: [
        .target(name: "DialogNative", dependencies: [.product(name: "Asuka", package: "asuka")], path: "swift"),
    ]
)
