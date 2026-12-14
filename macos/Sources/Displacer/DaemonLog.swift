import Foundation

/// What the daemon's log (daemon.log, slog text or JSON) says about its
/// last run: the build it started on, whether it stopped cleanly, and the
/// error it died of. The daemon can't say any of this once it is gone, and
/// /v1/info carries no build, so the app reads it here.
struct DaemonLog: Equatable {
    /// The last lines, for the Details disclosure.
    var tail: [String] = []
    /// When the log was last written: when a run that died stopped writing.
    var modified: Date?
    /// The build the last run started on ("0.9.4 (a1c3f2e, …)").
    var version: String?
    /// When the last run started, and when it stopped on purpose (nil:
    /// it never logged stopping, so it crashed or is still running).
    var startedAt: Date?
    var stoppedAt: Date?
    /// The first line of a panic or fatal error after the last start, and
    /// the line after it (where).
    var error: String?
    var errorWhere: String?
    /// The last run never logged "daemon stopping": it died (a panic, a
    /// kill), or it is still running.
    var unfinished: Bool { startedAt != nil && stoppedAt == nil }

    /// Reads the end of the log (up to 64 KiB).
    static func read(_ url: URL = Locator.daemonLog) -> DaemonLog {
        guard let h = try? FileHandle(forReadingFrom: url) else { return DaemonLog() }
        defer { try? h.close() }
        let size = (try? h.seekToEnd()) ?? 0
        let from = size > 65536 ? size - 65536 : 0
        try? h.seek(toOffset: from)
        let data = (try? h.readToEnd()) ?? Data()
        var log = parse(String(decoding: data, as: UTF8.self))
        log.modified = (try? FileManager.default.attributesOfItem(atPath: url.path))?[.modificationDate] as? Date
        return log
    }

    /// Reads a log's text. A Go panic's place is the frame after
    /// "goroutine N [running]:" and the source line under it.
    static func parse(_ text: String) -> DaemonLog {
        var log = DaemonLog()
        let lines = text.split(separator: "\n", omittingEmptySubsequences: true).map(String.init)
        log.tail = Array(lines.suffix(6))
        guard let start = lines.lastIndex(where: { $0.contains("daemon starting") }) else { return log }
        let line = lines[start]
        log.version = field(line, "version")
        log.startedAt = time(line)
        for (i, l) in lines[(start + 1)...].enumerated() {
            if l.contains("daemon stopping") {
                log.stoppedAt = time(l)
            }
            if log.error == nil, l.hasPrefix("panic:") || l.hasPrefix("fatal error:") {
                log.error = l
                let next = start + 1 + i + 1
                if let g = lines[next...].firstIndex(where: { $0.hasPrefix("goroutine ") }), g + 2 < lines.count {
                    let frame = lines[g + 1]
                    let fn = frame.lastIndex(of: "(").map { String(frame[..<$0]) } ?? frame
                    let at = lines[g + 2].trimmingCharacters(in: .whitespaces).split(separator: " ").first.map(String.init) ?? ""
                    log.errorWhere = (fn.split(separator: "/").last.map(String.init) ?? fn) + "  " + shortPath(at)
                }
            }
        }
        return log
    }

    /// A key's value in a slog text or JSON line: version="…" or "version":"…".
    static func field(_ line: String, _ key: String) -> String? {
        for pat in ["\(key)=\"", "\"\(key)\":\""] {
            if let r = line.range(of: pat) {
                let rest = line[r.upperBound...]
                if let end = rest.firstIndex(of: "\"") { return String(rest[..<end]) }
            }
        }
        if let r = line.range(of: "\(key)=") {
            return line[r.upperBound...].split(separator: " ").first.map(String.init)
        }
        return nil
    }

    /// A line's time: slog's time=RFC 3339, or JSON's "time".
    static func time(_ line: String) -> Date? {
        guard let t = field(line, "time") else { return nil }
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        if let d = f.date(from: t) { return d }
        f.formatOptions = [.withInternetDateTime]
        return f.date(from: t)
    }

    /// The path from internal/ on, from a full source path.
    private static func shortPath(_ p: String) -> String {
        if let r = p.range(of: "/internal/") { return "internal/" + p[r.upperBound...] }
        return p
    }
}

/// The build of the displacer binary the app runs (`displacer version`), once.
@MainActor
enum BinaryVersion {
    private static var cached: String??

    /// The binary's build, without the "displacer " its output starts
    /// with: "0.9.4 (a1c3f2e, 2026-12-12T…)". Nil when it can't be run.
    static func get() async -> String? {
        if let c = cached { return c }
        let out = try? await CLI.run(["version"])
        let prefix = "displacer "
        let v = out.map { $0.hasPrefix(prefix) ? String($0.dropFirst(prefix.count)) : $0 }
        cached = .some(v)
        return v
    }

    /// The version alone, without the commit and date: "0.9.4".
    static func short(_ v: String) -> String {
        v.split(separator: " ").first.map(String.init) ?? v
    }
}
