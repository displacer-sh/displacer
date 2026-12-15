#if DEBUG
import AppKit
import SwiftUI

/// The shot harness, debug builds only: `Displacer --render-shots DIR` draws the
/// menu bar panel's and the Unreachable screen's states from made-up data
/// (a made-up team, acme, with projects shop, atlas, …) to PNGs, and
/// quits. It touches no daemon.
@MainActor
enum Shots {
    /// Renders the shots when the app was started with `--render-shots DIR`,
    /// and says whether it did.
    static func renderIfAsked() -> Bool {
        let args = CommandLine.arguments
        guard let i = args.firstIndex(of: "--render-shots"), i + 1 < args.count else { return false }
        let dir = URL(fileURLWithPath: args[i + 1])
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let model = DaemonModel()
        let reach = Reachability(model: model)
        let panel = PanelState()
        let login = LoginItem()

        for (name, f, log) in panelStates() {
            model.load(f)
            reach.load(log: log, binary: "0.9.4 (a1c3f2e, 2026-12-12)")
            let v = MenuPanel(model: model, reach: reach, panel: panel, updater: AppUpdater(), openUI: { _ in })
                .environment(\.colorScheme, .dark)
            write(v, dir.appendingPathComponent("f-menubar-\(name).png"), dark: true)
        }
        for (name, state, f, log) in windowStates() {
            model.load(f)
            reach.load(log: log, binary: "0.9.4 (a1c3f2e, 2026-12-12)")
            reach.detailsOpen = name.hasSuffix("details")
            for (w, h) in [(1000.0, 625.0), (820.0, 600.0)] {
                for dark in [true, false] {
                    let v = ZStack(alignment: .topLeading) {
                        UnreachableView(state: state, model: model, reach: reach, loginItem: login, retry: {}, still: CGSize(width: w, height: h))
                        Lights().padding(.leading, 13).padding(.top, 14)
                    }
                    .frame(width: w, height: h)
                    .environment(\.colorScheme, dark ? .dark : .light)
                    write(v, dir.appendingPathComponent("f-unreachable-\(name)-\(Int(w))-\(dark ? "dark" : "light").png"), dark: dark)
                }
            }
        }
        for s in StatusIcon.allCases { writeIcon(s, dir) }
        return true
    }

    private static func write(_ v: some View, _ url: URL, dark: Bool) {
        let r = ImageRenderer(content: v.environment(\.stillFrame, true))
        r.scale = 2
        guard let img = r.nsImage, let tiff = img.tiffRepresentation, let rep = NSBitmapImageRep(data: tiff),
              let png = rep.representation(using: .png, properties: [:]) else { print("failed", url.lastPathComponent); return }
        try? png.write(to: url)
        print("wrote", url.path)
    }

    /// The status item on a dark and a light bar, at 4x so the pixels show.
    private static func writeIcon(_ s: StatusIcon, _ dir: URL) {
        let v = HStack(spacing: 16) {
            ForEach([(Color(hex: 0x262726), Color(hex: 0xedefee)), (Color(hex: 0xe4e4e4), Color(hex: 0x1d1d1f))], id: \.0.description) { bg, fg in
                HStack(spacing: 4) {
                    Image(nsImage: StatusIcon.image(s)).renderingMode(.template).foregroundStyle(fg)
                    if s != .idle && s != .down { Text(s == .problem ? "9" : "7").font(.system(size: 13)).foregroundStyle(fg) }
                }
                .frame(width: 60, height: 22, alignment: .leading)
                .padding(.horizontal, 8)
                .background(bg)
            }
        }
        .padding(8)
        .background(Color(hex: 0x131413))
        let r = ImageRenderer(content: v)
        r.scale = 4
        if let t = r.nsImage?.tiffRepresentation, let rep = NSBitmapImageRep(data: t), let png = rep.representation(using: .png, properties: [:]) {
            try? png.write(to: dir.appendingPathComponent("f-status-\(s.rawValue).png"))
        }
    }

    private struct Lights: View {
        var body: some View {
            HStack(spacing: 8) {
                ForEach(0..<3) { _ in Circle().fill(Color(dark: 0x4c4e4d, light: 0xd4d4d4)).frame(width: 12, height: 12) }
            }
        }
    }

    // MARK: data

    static func decode<T: Decodable>(_ t: T.Type, _ json: String) -> T {
        try! JSONDecoder().decode(t, from: Data(json.utf8))
    }

    static func sample(_ cpus: Int, _ pct: Double, _ used: Double, _ total: Double, _ n: Int) -> DaemonStats.Machine.Sample {
        decode(DaemonStats.Machine.Sample.self, #"{"cpus":\#(cpus),"cpuPercent":\#(pct),"memUsed":\#(UInt64(used * 1_073_741_824)),"memTotal":\#(UInt64(total * 1_073_741_824)),"containers":\#(n)}"#)
    }

    static func summary(_ up: Int) -> InstanceSummary {
        let svcs = (0..<up).map { #"{"service":"s\#($0)","state":"running"}"# }.joined(separator: ",")
        return decode(InstanceSummary.self, #"{"services":[\#(svcs)]}"#)
    }

    static func agent(_ name: String, up: Bool = true, why: String? = nil) -> String {
        #"{"name":"\#(name)","addr":"\#(name):7443","connected":\#(up),"path":"direct"\#(why.map { #","why":"\#($0)""# } ?? "")}"#
    }

    static func proj(_ id: String, _ state: String, branch: String? = nil, remote: String? = nil, why: String? = nil) -> String {
        let parts = id.split(separator: ".", maxSplits: 1).map(String.init)
        let inst = parts.count > 1 ? parts[1] : "base"
        var j = #"{"name":"\#(id)","project":"\#(parts[0])","instance":"\#(inst)","dir":"/Users/riley/src/\#(parts[0])","state":"\#(state)""#
        if let branch { j += #","branch":"\#(branch)""# }
        if let remote { j += #","remote":"\#(remote)""# }
        if let why { j += #","why":"\#(why)""# }
        return j + "}"
    }

    static func info(agents: [String], projects: [String], coding: [String] = []) -> DaemonInfo {
        decode(DaemonInfo.self, #"{"node":"riley-mbp","pid":4127,"agents":[\#(agents.joined(separator: ","))],"projects":[\#(projects.joined(separator: ","))],"codingAgents":[\#(coding.joined(separator: ","))]}"#)
    }

    static func coding(_ id: Int, _ client: String, _ inst: String?, dir: String = "/Users/riley/src/x") -> String {
        #"{"id":\#(id),"client":"\#(client)","dir":"\#(dir)","since":"2026-12-12T13:00:00Z"\#(inst.map { #","instance":"\#($0)""# } ?? "")}"#
    }

    static func event(_ project: String?, _ msg: String, _ time: String, state: String? = "up") -> DaemonEvent {
        decode(DaemonEvent.self, #"{"time":"\#(time)","message":"\#(msg)"\#(project.map { #","project":"\#($0)""# } ?? "")\#(state.map { #","state":"\#($0)""# } ?? "")}"#)
    }

    /// What the daemon would judge of a fixture: its attention entries, and
    /// its live state with the instances it lists as starting.
    static func attention(_ entries: [String]) -> [Attention] {
        decode([Attention].self, "[" + entries.joined(separator: ",") + "]")
    }

    static func live(_ state: String, starting: [String], problems: Int = 0) -> LiveState {
        let work = starting.map { #"{"instance":"\#($0)","doing":"starting"}"# }.joined(separator: ",")
        return decode(LiveState.self, #"{"state":"\#(state)","work":[\#(work)],"problems":\#(problems)}"#)
    }

    static let acme = decode(TeamSummary.self, #"{"name":"acme","people":6}"#)
    static let riley = decode(TeamSummary.self, #"{"name":"Personal","identity":"riley@example.com","people":1}"#)
    static let fleet = [agent("devbox"), agent("pg"), agent("hetzner-1"), agent("hetzner-2"), agent("hub (hub)")]
    static let stats: [String: DaemonStats.Machine.Sample] = [
        "riley-mbp": sample(8, 30, 6, 12, 14), "devbox": sample(10, 40, 9, 24, 11), "pg": sample(4, 20, 3, 8, 5),
        "hetzner-1": sample(128, 40, 120, 256, 41), "hetzner-2": sample(126, 38, 136, 284, 4),
    ]
    static let sums: [String: InstanceSummary] = ["shop": summary(14), "atlas": summary(9), "pantry": summary(3),
                                                  "notes-api": summary(6), "ledger": summary(4), "metrics": summary(7)]
    static let baseProjects = [proj("shop", "up"), proj("atlas", "up", remote: "hetzner-1"), proj("pantry", "up", remote: "devbox"),
                               proj("notes-api", "up", remote: "hetzner-1"), proj("ledger", "up", remote: "hetzner-2"),
                               proj("metrics", "down")]
    static func at(_ hm: String) -> Date {
        let f = DateFormatter(); f.dateFormat = "yyyy-MM-dd HH:mm"
        return f.date(from: "2026-12-12 " + hm)!
    }

    /// The panel's states: busy, quiet, with problems, a team of one,
    /// stopped and crashed, each with the daemon log it goes with.
    static func panelStates() -> [(String, ModelFixture, DaemonLog)] {
        let clean = DaemonLog.parse("time=2026-12-12T09:12:04.000-05:00 level=INFO msg=\"displacer daemon starting\" version=\"0.9.4 (a1c3f2e, 2026-12-12)\"\ntime=2026-12-12T09:41:02.000-05:00 level=INFO msg=\"daemon stopping\"")
        var d = ModelFixture()
        d.info = info(agents: fleet, projects: baseProjects + [
            proj("atlas.feat-rerank", "up", branch: "feat/rerank", remote: "hetzner-1"),
            proj("shop.fix-cart-total", "starting", branch: "fix/cart-total"),
            proj("notes-api.feat-search", "starting", branch: "feat/search", remote: "hetzner-1"),
        ], coding: [coding(1, "claude-code", "atlas.feat-rerank"), coding(2, "cursor", "shop.fix-cart-total"),
                    coding(3, "copilot", "notes-api.feat-search"), coding(4, "codex-mcp-client", nil, dir: "/Users/riley/src/tiles"),
                    coding(5, "claude-code", nil, dir: "/Users/riley/src/backfill")])
        d.syncing = ["atlas.feat-rerank"]
        d.attention = []
        d.liveState = live("live", starting: ["shop.fix-cart-total", "notes-api.feat-search"])
        d.machines = stats; d.summaries = sums; d.team = acme; d.pinned = ["shop", "atlas", "pantry"]; d.unseen = 7

        var q = ModelFixture()
        q.info = info(agents: fleet, projects: baseProjects)
        q.machines = stats; q.summaries = sums; q.team = acme; q.pinned = ["shop", "atlas", "pantry"]
        q.events = [event("shop", "db: own copy", "2026-12-12T13:21:00-05:00"), event("atlas", "qdrant moved to hetzner-1", "2026-12-12T13:58:00-05:00")]

        var p = ModelFixture()
        p.info = info(agents: [agent("devbox"), agent("pg"), agent("hetzner-1"), agent("hetzner-2", up: false, why: "no route to host"), agent("hub (hub)")],
                      projects: baseProjects + [
                        proj("shop.feat-billing", "failed", branch: "feat/billing", why: "api exited 1 ×4"),
                        proj("atlas.feat-rerank", "failed", branch: "feat/rerank", remote: "hetzner-1", why: "no room for qdrant on hetzner-1"),
                        proj("notes-api.feat-search", "starting", branch: "feat/search", remote: "hetzner-1"),
                      ], coding: [coding(3, "copilot", "notes-api.feat-search"), coding(2, "cursor", nil, dir: "/Users/riley/src/cart-total")])
        p.attention = attention([
            #"{"kind":"machine","subject":"hetzner-2","what":"unreachable","why":"no route to host","services":4}"#,
            #"{"kind":"instance","subject":"shop","instance":"shop.feat-billing","branch":"feat/billing","what":"api exited 1 ×4"}"#,
            #"{"kind":"instance","subject":"atlas","instance":"atlas.feat-rerank","branch":"feat/rerank","what":"no room for qdrant on hetzner-1"}"#,
        ])
        p.liveState = live("problem", starting: ["notes-api.feat-search"], problems: 3)
        p.machines = stats; p.summaries = sums; p.team = acme; p.pinned = ["shop", "atlas", "pantry"]; p.unseen = 9

        var s = ModelFixture()
        s.info = info(agents: [], projects: [proj("shop", "up"), proj("shop.feat-login", "starting", branch: "feat/login")],
                      coding: [coding(1, "claude-code", "shop.feat-login")])
        s.machines = ["riley-mbp": sample(8, 27, 9.4, 12, 6)]; s.summaries = ["shop": summary(5)]; s.team = riley; s.unseen = 2
        s.liveState = live("live", starting: ["shop.feat-login"])

        var dn = ModelFixture()
        dn.snapshot = Snapshot(info: q.info!, at: at("09:41"), machines: stats, summaries: sums, team: acme)
        dn.goneAt = at("09:41"); dn.stopRequested = true

        let crashLog = DaemonLog.parse(crashText)
        var cr = dn
        cr.snapshot = Snapshot(info: q.info!, at: at("13:07"), machines: stats, summaries: sums, team: acme)
        cr.stopRequested = false
        cr.goneAt = at("13:07")

        return [("default", d, clean), ("quiet", q, clean), ("problem", p, clean), ("solo", s, clean),
                ("down", dn, clean), ("crashed", cr, crashLog)]
    }

    static let crashText = """
    time=2026-12-12T10:55:02.000-05:00 level=INFO msg="displacer daemon starting" version="0.9.4 (a1c3f2e, 2026-12-12)" node=riley-mbp
    time=2026-12-12T14:07:31.000-05:00 level=INFO msg="link upgraded" peer=hetzner-2 path=p2p rtt=41ms
    time=2026-12-12T14:07:33.000-05:00 level=INFO msg="link lost" peer=devbox err="read: connection reset by peer"
    panic: runtime error: invalid memory address or nil pointer dereference
    [signal SIGSEGV: segmentation violation code=0x2 addr=0x40 pc=0x1029c4f10]
    goroutine 418 [running]:
    example.com/displacer/internal/mesh.(*Link).upgrade(0x0, {0x103a1e2c8, 0x14000a2c0f0})
            /Users/riley/src/displacer/internal/mesh/link.go:212 +0x40
    """

    /// The Unreachable screen's states, each with its fixture and log.
    static func windowStates() -> [(String, Unreachable, ModelFixture, DaemonLog)] {
        let states = panelStates()
        let down = states.first { $0.0 == "down" }!
        let crashed = states.first { $0.0 == "crashed" }!
        let quiet = states.first { $0.0 == "quiet" }!

        var st = ModelFixture()
        st.info = info(agents: [agent("devbox"), agent("pg"), agent("hetzner-1"),
                                #"{"name":"hetzner-2","addr":"h2","connected":false,"connecting":true}"#],
                       projects: [proj("shop", "up"), proj("atlas", "up"), proj("pantry", "up"), proj("notes-api", "starting"),
                                  proj("metrics", "starting"), proj("ingest", "starting"), proj("ledger", "starting")])
        st.startedAt = Date().addingTimeInterval(-4)
        st.startSteps = ["docker": st.startedAt!.addingTimeInterval(0.038), "socket": st.startedAt!.addingTimeInterval(0.1)]
        st.snapshot = down.1.snapshot

        var dk = quiet.1
        dk.statsErrors = ["riley-mbp": "Cannot connect to the Docker daemon at unix:///Users/riley/.orbstack/run/docker.sock. Is the docker daemon running?"]
        dk.snapshot = Snapshot(info: quiet.1.info!, at: at("13:52"), machines: stats, summaries: sums, team: acme)

        let vlog = DaemonLog.parse("time=2026-12-12T09:12:04.000-05:00 level=INFO msg=\"displacer daemon starting\" version=\"0.9.2 (77d0b19, 2026-12-03)\"")
        return [("down", .down, down.1, down.2), ("down-details", .down, down.1, down.2),
                ("starting", .starting, st, down.2),
                ("crashed", .crashed, crashed.1, crashed.2), ("crashed-details", .crashed, crashed.1, crashed.2),
                ("version", .version(daemon: "0.9.2 (77d0b19, 2026-12-03)", binary: "0.9.4 (a1c3f2e, 2026-12-12)"), quiet.1, vlog),
                ("docker", .docker(dk.statsErrors["riley-mbp"]!), dk, quiet.2)]
    }
}
#endif
