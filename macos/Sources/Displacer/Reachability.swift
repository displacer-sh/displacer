import Foundation
import Observation

/// Why the window can't show the UI.
enum Unreachable: Equatable {
    /// The daemon isn't running; it stopped on purpose, or was never started.
    case down
    /// A start is under way: the startup trail.
    case starting
    /// It died without stopping (a panic, a kill).
    case crashed
    /// It runs a different build from the displacer binary this app runs.
    case version(daemon: String, binary: String)
    /// Docker on this Mac can't be reached (the daemon may be up).
    case docker(String)
    /// The daemon is up but its UI couldn't be loaded.
    case web(String)
}

/// Works out the window's Unreachable state from the daemon model, the
/// daemon's log and the displacer binary's build.
@MainActor @Observable
final class Reachability {
    @ObservationIgnored let model: DaemonModel
    private(set) var log = DaemonLog()
    private(set) var binary: String?
    /// "Later" on the version screen: not again for this daemon.
    var laterPID: Int?
    /// The screen's Details disclosure is open, and what was just copied
    /// (view state @State would hold; its macro ships only with Xcode).
    var detailsOpen = CommandLine.arguments.contains("--details")
    private(set) var copied: String?

    /// Notes that `s` was just copied, for a second and a half.
    func copied(_ s: String) {
        copied = s
        Task { try? await Task.sleep(for: .seconds(1.5)); if copied == s { copied = nil } }
    }

    init(model: DaemonModel) { self.model = model }

    /// Re-reads the log and the binary's build.
    func reload() async {
        let l = await Task.detached { DaemonLog.read() }.value
        if l != log { log = l }
        if binary == nil { binary = await BinaryVersion.get() }
    }

    /// Why the window can't show the UI now, or nil when it can.
    func state(webProblem: String?) -> Unreachable? {
        let m = model
        guard let info = m.info else {
            if m.startedAt != nil { return .starting }
            if let e = m.lastError, e.lowercased().contains("docker") { return .docker(e) }
            if log.unfinished && !m.stopRequested { return .crashed }
            return .down
        }
        if m.startedAt != nil && m.startSteps["web"] == nil { return .starting }
        if let e = m.dockerError { return .docker(e) }
        if let d = log.version, let b = binary, laterPID != info.pid, Self.build(d) != Self.build(b) {
            return .version(daemon: d, binary: b)
        }
        if let p = webProblem { return .web(p) }
        return nil
    }

    /// What tells two builds apart: the commit in "0.9.4 (a1c3f2e, …)",
    /// else the text before the date. Only the commit counts when there is
    /// one, so text around it (a stray prefix) can't make one build look
    /// like two and offer a restart onto itself.
    static func build(_ v: String) -> String {
        if let open = v.firstIndex(of: "(") {
            let inside = v[v.index(after: open)...]
            let commit = inside.prefix { $0 != "," && $0 != ")" }.trimmingCharacters(in: .whitespaces)
            if !commit.isEmpty { return commit }
        }
        return v.split(separator: ",").first.map { String($0).trimmingCharacters(in: CharacterSet(charactersIn: ") ")) } ?? v
    }
}

#if DEBUG
extension Reachability {
    /// Replaces the log and the binary's build, for the shot harness.
    func load(log: DaemonLog, binary: String?) {
        self.log = log
        self.binary = binary
    }
}
#endif
