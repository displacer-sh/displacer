// swift-tools-version:6.0
// The macOS app for displacer: a menu bar item showing the daemon's state,
// and a window with the app's UI. build.sh builds bin/Displacer.app.
//
// The Fonts resource is the poster face and its licence. build.sh copies the
// resource bundle SwiftPM makes of it into Contents/Resources.
//
// Sparkle installs updates when a person asks (Updater.swift). It's a
// framework, so the app looks for it in Contents/Frameworks, where
// build.sh copies and signs it.
//
// The target builds in the Swift 5 language mode with complete concurrency
// checking, so a data race is a warning here and an error in Swift 6 mode.
import PackageDescription

let package = Package(
    name: "Displacer",
    platforms: [.macOS(.v15)],
    dependencies: [
        .package(url: "https://github.com/sparkle-project/Sparkle", from: "2.6.0"),
    ],
    targets: [
        .executableTarget(
            name: "Displacer",
            dependencies: [.product(name: "Sparkle", package: "Sparkle")],
            path: "Sources/Displacer",
            resources: [.copy("Fonts")],
            swiftSettings: [
                .swiftLanguageMode(.v5),
                .enableUpcomingFeature("StrictConcurrency"),
            ],
            linkerSettings: [.unsafeFlags(["-Xlinker", "-rpath", "-Xlinker", "@executable_path/../Frameworks"])]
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
