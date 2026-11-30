// swift-tools-version: 5.9

import PackageDescription

let package = Package(
    name: "safe_native",
    platforms: [
        .iOS("13.0")
    ],
    products: [
        .library(name: "safe-native", targets: ["safe_native"])
    ],
    dependencies: [],
    targets: [
        .target(
            name: "safe_native",
            path: "Sources/safe_native"
        )
    ]
)
