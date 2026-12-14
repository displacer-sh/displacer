// swift-tools-version:6.0
// The macOS app for displacer: a menu bar item showing the daemon's state,
// and a window with the app's UI. build.sh builds bin/Displacer.app.
//
// The Fonts resource is the poster face and its licence. build.sh copies the
// resource bundle SwiftPM makes of it into Contents/Resources.
//
// The target builds in the Swift 5 language mode with complete concurrency
// checking, so a data race is a warning here and an error in Swift 6 mode.
import PackageDescription

let package = Package(
    name: "Displacer",
    platforms: [.macOS(.v15)],
    targets: [
        .executableTarget(
            name: "Displacer",
            path: "Sources/Displacer",
            resources: [.copy("Fonts")],
            swiftSettings: [
                .swiftLanguageMode(.v5),
                .enableUpcomingFeature("StrictConcurrency"),
            ]
        ),
        .testTarget(
            name: "DisplacerTests",
            dependencies: ["Displacer"],
            path: "Tests/DisplacerTests",
            swiftSettings: [
                .swiftLanguageMode(.v5),
                .enableUpcomingFeature("StrictConcurrency"),
            ]
        ),
    ]
)
