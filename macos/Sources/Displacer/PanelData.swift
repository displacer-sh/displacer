import Foundation

/// What the menu bar panel and the status item show, derived from the
/// daemon model: problems with the one action that answers each, live
/// work, the fleet's free capacity, and the projects to list.
extension DaemonModel {
    /// A problem row: what it's about, its line, and the page that answers it.
    struct Problem: Identifiable {
        let id: String
        /// A glyph name (GlyphSVG) for what it is about.
        let glyph: String
        let subject: String
        /// A branch, set in mono before the line.
        let branch: String?
        let line: String
        let action: String
        let path: String?
    }

    /// An instance with work in progress, and the coding agent attached to it.
    struct Live: Identifiable {
        let instance: DaemonInfo.Project
        let doing: String
        let agent: DaemonInfo.CodingAgent?
        var id: String { instance.name }
    }

    /// The machines up, and their free CPU and memory (GiB) in all.
    struct Fleet {
        let up: Int
        let of: Int
        let solo: Bool
        let cpuFree: Double, cpuTotal: Double
        let memFree: Double, memTotal: Double
        var hasFigures: Bool { cpuTotal > 0 }
    }

    /// A project and its instances, base first (the daemon's order).
    struct ProjectRow: Identifiable {
        let project: String
        let instances: [DaemonInfo.Project]
        var id: String { project }
        var base: DaemonInfo.Project? { instances.first { $0.instance == "base" } }
        /// The instance its pages are under: the base, else the first.
        var main: DaemonInfo.Project { base ?? instances[0] }
    }

    /// What needs a look, as the daemon's attention lists it.
    var problems: [Problem] {
        guard let info else { return [] }
        return Self.problems(attention ?? [], info: info)
    }

    /// The panel's rows for the daemon's attention entries, in its order:
    /// this Mac's Docker, then machines, then instances. A kind this app
    /// doesn't know yet is shown plainly.
    static func problems(_ attention: [Attention], info: DaemonInfo) -> [Problem] {
        attention.map { a in
            switch a.kind {
            case "docker":
                return Problem(id: "docker", glyph: "h:apple", subject: "This Mac", branch: nil,
                               line: "Docker isn’t reachable" + (a.why.map { " · " + firstClause($0) } ?? ""),
                               action: "Open", path: nil)
            case "machine":
                return Problem(id: "m:" + a.subject, glyph: "h:linux", subject: a.subject, branch: nil,
                               line: machineLine(a, info: info), action: "Open", path: "/machines/" + escape(a.subject))
            case "instance":
                let id = a.instance ?? a.subject
                return Problem(id: "p:" + id, glyph: "project.iso", subject: a.subject,
                               branch: a.branch.flatMap { $0.isEmpty ? nil : $0 }, line: firstClause(a.what),
                               action: "Open", path: "/p/" + escape(id) + "/activity")
            default:
                return Problem(id: a.kind + ":" + a.subject, glyph: "alert", subject: a.subject, branch: nil,
                               line: firstClause(a.what), action: "Open", path: nil)
            }
        }
    }

    /// A down machine's line: why it is down, and what of the person's it
    /// takes with it (the instances placed there, else its services).
    private static func machineLine(_ a: Attention, info: DaemonInfo) -> String {
        var line = a.why.map(firstClause) ?? a.what
        let n = info.projects.filter { $0.remote == a.subject }.count
        let s = a.services ?? 0
        if n > 0 {
            line += n == 1 ? " · 1 instance’s services" : " · \(n) instances’ services"
        } else if s > 0 {
            line += s == 1 ? " · 1 service" : " · \(s) services"
        }
        return line
    }

    /// The daemon's work in progress, at most five, with the app's own
    /// syncs merged in.
    var live: [Live] {
        guard let info else { return [] }
        return Self.live(liveState, info: info, syncing: syncing)
    }

    /// The work in `state` and the app's own syncs, by instance, at most five.
    static func live(_ state: LiveState?, info: DaemonInfo, syncing: Set<String>) -> [Live] {
        var doing: [String: String] = [:]
        for w in state?.work ?? [] where doing[w.instance] == nil { doing[w.instance] = w.doing }
        let agents = info.codingAgents ?? []
        return info.projects.compactMap { p -> Live? in
            guard let d = syncing.contains(p.name) ? "syncing" : doing[p.name] else { return nil }
            return Live(instance: p, doing: d, agent: agents.first { $0.instance == p.name })
        }.prefix(5).map { $0 }
    }

    /// Coding agents connected, with nothing of theirs in `live`.
    var working: [DaemonInfo.CodingAgent] {
        let busy = Set(live.map(\.id))
        return (info?.codingAgents ?? []).filter { $0.instance.map { !busy.contains($0) } ?? true }
    }

    /// This Mac and the connected machines' free capacity.
    var fleet: Fleet {
        guard let info else { return Fleet(up: 0, of: 0, solo: true, cpuFree: 0, cpuTotal: 0, memFree: 0, memTotal: 0) }
        let ms = info.machines
        var cpuFree = 0.0, cpuTotal = 0.0, memFree = 0.0, memTotal = 0.0
        for name in [info.node] + ms.filter(\.connected).map(\.name) {
            guard let s = machines[name] else { continue }
            let cpus = Double(s.cpus ?? 0)
            cpuTotal += cpus
            cpuFree += cpus * max(0, 1 - s.cpuPercent / 100)
            memTotal += Double(s.memTotal) / 1_073_741_824
            memFree += Double(s.memTotal - min(s.memUsed, s.memTotal)) / 1_073_741_824
        }
        return Fleet(up: 1 + ms.filter(\.connected).count, of: 1 + ms.count, solo: ms.isEmpty,
                     cpuFree: cpuFree, cpuTotal: cpuTotal, memFree: memFree, memTotal: memTotal)
    }

    /// Every project, grouped.
    var projectRows: [ProjectRow] {
        var order: [String] = []
        var by: [String: [DaemonInfo.Project]] = [:]
        for p in info?.projects ?? [] {
            if by[p.project] == nil { order.append(p.project) }
            by[p.project, default: []].append(p)
        }
        return order.map { ProjectRow(project: $0, instances: by[$0]!) }
    }

    /// The pinned projects, in their order, and the other active ones.
    var listed: (pinned: [ProjectRow], active: [ProjectRow]) {
        let rows = projectRows
        let pins = pinned ?? []
        let pinnedRows = pins.compactMap { name in rows.first { $0.project == name } }
        let active = rows.filter { r in
            !pins.contains(r.project) && r.instances.contains { $0.state != "down" && $0.state != "stopped" }
        }
        return (pinnedRows, active)
    }

    /// A row's state: a problem count, live, or its running services.
    enum RowEnd { case bad(Int), live, count(Int), none }

    /// An instance counts as bad when the daemon's attention names it or
    /// its machine is down, and live when the daemon lists work on it or
    /// the app is syncing it.
    func rowEnd(_ r: ProjectRow) -> RowEnd {
        Self.rowEnd(r, info: info, attention: attention ?? [], live: liveState, syncing: syncing, summaries: summaries)
    }

    /// The state at a row's end, from the daemon's answers.
    static func rowEnd(_ r: ProjectRow, info: DaemonInfo?, attention: [Attention], live: LiveState?,
                       syncing: Set<String>, summaries: [String: InstanceSummary]) -> RowEnd {
        let down = Set(info?.machines.filter(\.isDown).map(\.name) ?? [])
        let named = Set(attention.filter { $0.kind == "instance" }.compactMap(\.instance))
        let bad = r.instances.filter { named.contains($0.name) || ($0.remote.map(down.contains) ?? false) }.count
        if bad > 0 { return .bad(bad) }
        let busy = syncing.union(live?.work.map(\.instance) ?? [])
        if r.instances.contains(where: { busy.contains($0.name) }) { return .live }
        if let b = r.base, let s = summaries[b.name] { return .count(s.up) }
        return .none
    }

    /// The status item's state now.
    var statusIcon: StatusIcon {
        Self.statusIcon(running: info != nil, live: liveState, syncing: !syncing.isEmpty)
    }

    /// The status item's state: down with no daemon, else the daemon's
    /// overall state, live as well while the app's own sync runs.
    static func statusIcon(running: Bool, live: LiveState?, syncing: Bool) -> StatusIcon {
        guard running else { return .down }
        switch live?.state {
        case "problem": return .problem
        case "live": return .live
        default: return syncing ? .live : .idle
        }
    }

    /// A name percent-encoded for a path in the UI.
    static func escape(_ s: String) -> String {
        s.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? s
    }

    /// The part of a reason before its first semicolon or line break, cut
    /// to 64 characters. The panel's line is short, and the page has the rest.
    static func firstClause(_ s: String) -> String {
        let cut = s.split(whereSeparator: { $0 == ";" || $0 == "\n" }).first.map(String.init) ?? s
        return cut.count > 64 ? String(cut.prefix(63)) + "…" : cut
    }
}

/// A coding agent's name and mark, by the name its MCP client gives
/// (internal/marks/agent.go). nil mark: displacer's agent glyph.
enum CodingAgentMark {
    private static let rules: [(slug: String?, match: String, name: String)] = [
        ("claude", "claude-code", "Claude Code"), ("claude", "claude", "Claude"), (nil, "codex", "Codex"),
        ("cursor", "cursor", "Cursor"), ("googlegemini", "gemini", "Gemini CLI"), ("githubcopilot", "copilot", "GitHub Copilot"),
        ("windsurf", "windsurf", "Windsurf"), ("cline", "cline", "Cline"),
    ]

    /// The agent's glyph and display name.
    static func of(_ a: DaemonInfo.CodingAgent) -> (glyph: String, name: String) {
        let s = (a.client + " " + (a.title ?? "")).lowercased()
        if let r = rules.first(where: { s.contains($0.match) }) {
            return (r.slug.map { "b:" + $0 } ?? "agent", r.name)
        }
        return ("agent", a.title ?? a.client)
    }
}
