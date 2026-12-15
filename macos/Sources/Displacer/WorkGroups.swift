import Foundation

/// The coding agents of one kind in one place, as the panel's working row
/// shows them: several often share one checkout, so one entry stands for
/// them all instead of repeating its branch.
struct WorkGroup: Equatable {
    /// The project, with the branch when it is a worktree's.
    let place: String
    let first: DaemonInfo.CodingAgent
    let n: Int
    /// What the group's agents last asked displacer for, each said once.
    let doing: [String]

    /// The group's identity: its place and kind of agent.
    var id: String { place + "\u{0}" + CodingAgentMark.of(first).name }
}

enum WorkLines {
    /// workGroups folds agents by place and kind, in the order each first appears.
    static func workGroups(_ agents: [DaemonInfo.CodingAgent], projects: [DaemonInfo.Project]) -> [WorkGroup] {
        let byID = Dictionary(projects.map { ($0.name, $0) }, uniquingKeysWith: { a, _ in a })
        var out: [WorkGroup] = []
        for a in agents {
            let place: String
            if let i = a.instance, let p = byID[i] {
                let br = p.branch ?? ""
                place = p.instance == "base" || br.isEmpty ? p.project : p.project + " " + br
            } else {
                place = URL(fileURLWithPath: a.dir).lastPathComponent
            }
            let kind = CodingAgentMark.of(a).name
            let doing = a.doing.flatMap { $0.isEmpty ? nil : $0 }
            if let k = out.firstIndex(where: { $0.place == place && CodingAgentMark.of($0.first).name == kind }) {
                let g = out[k]
                let ds = doing.map { g.doing.contains($0) ? g.doing : g.doing + [$0] } ?? g.doing
                out[k] = WorkGroup(place: place, first: g.first, n: g.n + 1, doing: ds)
            } else {
                out.append(WorkGroup(place: place, first: a, n: 1, doing: doing.map { [$0] } ?? []))
            }
        }
        return out
    }

    /// workLine is the groups in a line: "displacer ×4", or with one group
    /// what its agents asked for: "displacer ×2 · editing api".
    static func workLine(_ groups: [WorkGroup]) -> String {
        let places = groups.map { $0.n > 1 ? "\($0.place) ×\($0.n)" : $0.place }
        if groups.count == 1, let g = groups.first, !g.doing.isEmpty {
            return ([places[0]] + g.doing).joined(separator: " · ")
        }
        return places.joined(separator: " · ")
    }
}
