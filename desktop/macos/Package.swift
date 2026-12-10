// swift-tools-version: 5.9
import PackageDescription

let package = Package(
    name: "UnburnMenuBar",
    platforms: [.macOS(.v13)],
    products: [
        .executable(name: "UnburnMenuBar", targets: ["UnburnMenuBar"])
    ],
    targets: [
        .executableTarget(
            name: "UnburnMenuBar",
            path: "Sources"
        )
    ]
)
