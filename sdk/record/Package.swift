// swift-tools-version:5.9
// The platform/record package's Swift, for iOS and macOS: the Asuka CLI builds it
// with the apps that import the package (asuka platform generate).
import PackageDescription

let package = Package(
    name: "RecordNative",
    platforms: [.iOS("16.0"), .macOS("11.0")],
    products: [.library(name: "RecordNative", targets: ["RecordNative"])],
    dependencies: [
        .package(url: "https://github.com/egoist/asuka", from: "0.1.0"),
    ],
    targets: [
        .target(name: "RecordNative", dependencies: [.product(name: "Asuka", package: "asuka")], path: "swift"),
    ]
)
