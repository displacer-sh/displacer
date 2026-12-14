import Foundation

/// Where displacer's files and binary are, found the way the CLI finds them.
enum Locator {
    /// The config directory: $DISPLACER_CONFIG_DIR, else ~/.config/displacer
    /// (internal/config.DefaultDir; also on macOS).
    static var configDir: URL {
        let env = ProcessInfo.processInfo.environment
        if let d = env["DISPLACER_CONFIG_DIR"]?.trimmingCharacters(in: .whitespaces), !d.isEmpty {
            return URL(fileURLWithPath: (d as NSString).expandingTildeInPath)
        }
        return FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent(".config/displacer")
    }

    /// The daemon's control socket (config.Config.SocketPath).
    static var socketPath: String { configDir.appendingPathComponent("ctl.sock").path }

    /// The daemon's log (config.Config.DaemonLogPath).
    static var daemonLog: URL { configDir.appendingPathComponent("daemon.log") }

    /// Directories a GUI app's thin PATH lacks but a shell would have.
    static var extraPath: [String] {
        let home = FileManager.default.homeDirectoryForCurrentUser.path
        return ["\(home)/.local/bin", "/opt/homebrew/bin", "/usr/local/bin", "\(home)/go/bin"]
    }

    /// The displacer binary, first of: one bundled in the app
    /// (Contents/Helpers/displacer), one next to the app (bin/displacer
    /// beside bin/Displacer.app), ~/.local/bin, then PATH and the usual
    /// install directories.
    static var binary: URL? {
        let fm = FileManager.default
        let app = Bundle.main.bundleURL
        var candidates = [
            app.appendingPathComponent("Contents/Helpers/displacer"),
            app.deletingLastPathComponent().appendingPathComponent("displacer"),
        ]
        let path = (ProcessInfo.processInfo.environment["PATH"] ?? "").split(separator: ":").map(String.init)
        for dir in extraPath.prefix(1) + path + extraPath.dropFirst() {
            candidates.append(URL(fileURLWithPath: dir).appendingPathComponent("displacer"))
        }
        return candidates.first { fm.isExecutableFile(atPath: $0.path) }
    }

    /// The environment to run the binary in: ours, with a fuller PATH, so a
    /// daemon started from here finds docker and its helpers.
    static var childEnvironment: [String: String] {
        var env = ProcessInfo.processInfo.environment
        var path = (env["PATH"] ?? "/usr/bin:/bin:/usr/sbin:/sbin").split(separator: ":").map(String.init)
        for d in extraPath where !path.contains(d) { path.append(d) }
        env["PATH"] = path.joined(separator: ":")
        return env
    }
}

/// Runs the displacer binary and collects its output.
enum CLI {
    /// A run that failed, with its output or a line saying so.
    struct Failure: Error, LocalizedError {
        let message: String
        var errorDescription: String? { message }
    }

    /// Runs `displacer args…` to completion, off the main thread.
    static func run(_ args: [String]) async throws -> String {
        guard let bin = Locator.binary else {
            throw Failure(message: "displacer not found (looked in the app, next to it, ~/.local/bin and PATH)")
        }
        return try await withCheckedThrowingContinuation { cont in
            let p = Process()
            p.executableURL = bin
            p.arguments = args
            p.environment = Locator.childEnvironment
            let out = Pipe()
            p.standardOutput = out
            p.standardError = out
            p.standardInput = FileHandle.nullDevice
            p.terminationHandler = { proc in
                let data = out.fileHandleForReading.readDataToEndOfFile()
                let text = String(decoding: data, as: UTF8.self).trimmingCharacters(in: .whitespacesAndNewlines)
                if proc.terminationStatus == 0 {
                    cont.resume(returning: text)
                } else {
                    cont.resume(throwing: Failure(message: text.isEmpty ? "displacer \(args.joined(separator: " ")) failed" : text))
                }
            }
            do { try p.run() } catch { cont.resume(throwing: error) }
        }
    }
}
