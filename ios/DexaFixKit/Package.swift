// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "DexaFixKit",
    platforms: [.iOS(.v17), .macOS(.v14)],
    products: [
        .library(name: "DexaFixKit", targets: ["DexaFixKit"])
    ],
    targets: [
        .target(name: "DexaFixKit"),
        .testTarget(name: "DexaFixKitTests", dependencies: ["DexaFixKit"]),
    ]
)
