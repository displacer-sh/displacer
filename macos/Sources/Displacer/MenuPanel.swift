import AppKit
import SwiftUI

/// View state for the panel that SwiftUI's @State would hold, kept in an
/// object so it outlives the panel's view.
@MainActor @Observable
final class PanelState {
    /// The row under the pointer.
    var hovered: String?
    /// The panel's window, kept fitted to the content and pinned under the
    /// menu bar (fit).
    @ObservationIgnored weak var window: NSWindow? {
        didSet {
            guard let window, window !== oldValue else { return }
            observers.forEach(NotificationCenter.default.removeObserver)
            let names: [Notification.Name] = [NSWindow.didResizeNotification, NSWindow.didMoveNotification,
                                              NSWindow.didBecomeKeyNotification, NSWindow.didChangeOcclusionStateNotification]
            observers = names.map { name in
                NotificationCenter.default.addObserver(forName: name, object: window, queue: .main) { [weak self] _ in
                    MainActor.assumeIsolated { self?.fit() }
                }
            }
            fit()
        }
    }
    @ObservationIgnored private var observers: [NSObjectProtocol] = []
    /// The panel content's height as last laid out; 0 until it has been.
    /// A change refits the window after SwiftUI's layout pass rather than
    /// inside it. The fit reads the height then, so a burst of changes ends
    /// at the last one.
    @ObservationIgnored var contentHeight: CGFloat = 0 {
        didSet {
            guard abs(contentHeight - oldValue) > 0.5 else { return }
            DispatchQueue.main.async { [weak self] in self?.fit() }
        }
    }
    @ObservationIgnored private var fitting = false
    @ObservationIgnored private var refit = false

    /// Makes the window exactly the content's height with its top edge
    /// just under the menu bar, and redraws the shadow for that frame.
    ///
    /// SwiftUI sizes and places MenuBarExtra's window too: on opening, on
    /// each change of the content, and with its top 2 pt below the menu
    /// bar. A fit that ran only when the content's height changed would
    /// leave the window taller than the content after any later resize,
    /// with the content in the middle of a clear window under a shadow the
    /// window's size. So the fit runs after every resize, move and showing
    /// of the window, whoever caused it.
    ///
    /// A resize or move made from inside the fit (SwiftUI answering it)
    /// comes back here. The fit then goes round again, a few times at most,
    /// so it has the last word. AppKit moves `setFrame`'s top 2 pt below the
    /// menu bar but keeps `setFrameTopLeftPoint`'s, so the fit sizes with
    /// one and places with the other.
    func fit() {
        guard let w = window, let screen = w.screen ?? NSScreen.main else { return }
        if fitting { refit = true; return }
        fitting = true
        defer { fitting = false }
        let top = screen.visibleFrame.maxY
        for _ in 0..<3 {
            refit = false
            let height = contentHeight > 0
                ? w.frameRect(forContentRect: NSRect(x: 0, y: 0, width: w.frame.width, height: contentHeight)).height
                : w.frame.height
            if abs(w.frame.height - height) > 0.5 {
                w.setFrame(NSRect(x: w.frame.minX, y: top - height, width: w.frame.width, height: height), display: true)
            }
            if abs(w.frame.maxY - top) > 0.5 {
                w.setFrameTopLeftPoint(NSPoint(x: w.frame.minX, y: top))
            }
            if !refit { break }
        }
        w.invalidateShadow()
    }
}

/// The menu bar panel: problems, each with the one action that answers it;
/// live work; what changed since the person looked; the fleet's free
/// capacity; pinned and active projects; and the menu. It's always dark,
/// since it's a popover, the palette's one lighter surface (``H``).
struct MenuPanel: View {
    let model: DaemonModel
    let reach: Reachability
    let panel: PanelState
    let updater: AppUpdater
    let openUI: (String?) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            header
            if model.info != nil {
                running
            } else {
                down
                PanelRule()
                menu(down: true)
            }
        }
        .padding(.vertical, 6)
        .frame(width: 360)
        .font(.system(size: 13))
        .foregroundStyle(H.text)
        .background(H.pop)
        .environment(\.colorScheme, .dark)
        .background(WindowFinder { panel.window = $0 })
        .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { panel.contentHeight = $0 }
        .onAppear { model.panelOpen = true }
        .onDisappear { model.panelOpen = false }
    }

    // MARK: running

    @ViewBuilder private var running: some View {
        let problems = model.problems
        let live = model.live
        let working = model.working
        if !problems.isEmpty { problemBox(problems) }
        if !live.isEmpty {
            SectionHead(label: "Now", count: "\(live.count)")
            ForEach(Array(live.enumerated()), id: \.element.id) { i, l in nowRow(l, animated: i == 0) }
        }
        if !working.isEmpty { workingRow(working) }
        if live.isEmpty && working.isEmpty && problems.isEmpty, !model.events.isEmpty { lastChanges }
        if !(live.isEmpty && working.isEmpty && problems.isEmpty && model.events.isEmpty) { PanelRule() }
        if model.unseen > 0 { sinceRow }
        fleetRow(model.fleet)
        if model.fleet.solo {
            PanelRow(id: "add", panel: panel, height: 28, action: { openUI("/machines/add") }) {
                Glyph("new", size: 16, tint: .text2)
                Text("Add a machine")
                Spacer()
                Glyph("chevron-right", size: 12, tint: .text2)
            }
        }
        projects
        PanelRule()
        if let o = model.appOffer, o.suggested, let v = o.version { updateRow(v) }
        menu(down: false)
        if let busy = model.busy {
            HStack(spacing: 8) {
                Trail(color: H.displacer, animated: true)
                Text(busy).font(.system(size: 12)).foregroundStyle(H.text2)
            }
            .padding(.horizontal, 14).padding(.vertical, 4)
        }
        if let e = model.lastError {
            Text(e).font(.system(size: 12)).foregroundStyle(H.bad).lineLimit(3).padding(.horizontal, 14).padding(.vertical, 4)
        }
    }

    private var header: some View {
        let team = model.team ?? model.snapshot?.team
        let hub = model.info?.hub
        return HStack(spacing: 8) {
            CrescentLogo(disc: H.text, dots: H.displacer).frame(width: 20, height: 14)
            Text(team?.title ?? "displacer").fontWeight(.semibold)
            if let hub {
                HStack(spacing: 5) {
                    if hub.isDown {
                        Glyph("alert", size: 13, tint: .bad)
                    } else {
                        Circle().fill(hub.connected ? H.ok : H.mid).frame(width: 6, height: 6)
                    }
                    Text("hub")
                }
                .font(.system(size: 12))
                .foregroundStyle(hub.isDown ? H.bad : H.text2)
                .help(hub.isDown ? (hub.why ?? "the hub is unreachable") : hub.addr)
            }
            Spacer()
        }
        .frame(height: 34)
        .padding(.horizontal, 14)
        .padding(.bottom, 2)
    }

    private func problemBox(_ ps: [DaemonModel.Problem]) -> some View {
        VStack(spacing: 0) {
            ForEach(ps) { p in
                PanelRow(id: "pb:" + p.id, panel: panel, height: nil, hover: H.koHover, action: { openUI(p.path) }) {
                    HStack(alignment: .top, spacing: 8) {
                        Glyph("alert", size: 16, tint: .bad).padding(.top, 1)
                        VStack(alignment: .leading, spacing: 3) {
                            HStack(spacing: 6) {
                                Glyph(p.glyph, size: 14, tint: .text2, surface: Tint(0x271d1d))
                                Text(p.subject).fontWeight(.semibold).lineLimit(1)
                            }
                            (Text(p.branch.map { $0 + " · " } ?? "").font(.system(size: 12, design: .monospaced))
                                + Text(p.line))
                                .font(.system(size: 12)).foregroundStyle(H.text2)
                                .lineLimit(2).fixedSize(horizontal: false, vertical: true)
                        }
                        Spacer(minLength: 8)
                        PanelButton(p.action) { openUI(p.path) }
                    }
                    .padding(.vertical, 7)
                }
            }
        }
        .padding(.vertical, 2)
        .background(RoundedRectangle(cornerRadius: 10).fill(H.koFill))
        .overlay(RoundedRectangle(cornerRadius: 10).stroke(H.bad.opacity(0.7), lineWidth: 1))
        .padding(.horizontal, 8)
        .padding(.bottom, 6)
    }

    private func nowRow(_ l: DaemonModel.Live, animated: Bool) -> some View {
        let p = l.instance
        let branch = p.branch.flatMap { $0.isEmpty ? nil : $0 } ?? p.instance
        return PanelRow(id: "nw:" + l.id, panel: panel, height: nil, action: { openUI("/p/" + DaemonModel.escape(p.name) + "/activity") }) {
            HStack(alignment: .top, spacing: 10) {
                AgentTile(glyph: l.agent.map { CodingAgentMark.of($0).glyph } ?? "project", size: 24)
                    .help(l.agent.map { CodingAgentMark.of($0).name } ?? p.project)
                VStack(alignment: .leading, spacing: 4) {
                    HStack(alignment: .firstTextBaseline) {
                        Text(branch).font(.system(size: 12, design: .monospaced)).lineLimit(1).truncationMode(.middle)
                        Spacer(minLength: 8)
                        Text(p.project).font(.system(size: 12)).foregroundStyle(H.text2)
                    }
                    HStack(spacing: 6) {
                        Trail(color: H.displacer, animated: animated)
                        Text(l.doing).font(.system(size: 12)).foregroundStyle(H.displacer)
                    }
                }
            }
            .padding(.vertical, 6)
        }
    }

    private func workingRow(_ agents: [DaemonInfo.CodingAgent]) -> some View {
        let groups = WorkLines.workGroups(agents, projects: model.info?.projects ?? [])
        return PanelRow(id: "wk", panel: panel, height: 32, action: { openUI("/") }) {
            HStack(spacing: 3) {
                ForEach(groups.prefix(4), id: \.id) { g in
                    AgentTile(glyph: CodingAgentMark.of(g.first).glyph, size: 20).help(CodingAgentMark.of(g.first).name)
                }
            }
            Text(WorkLines.workLine(groups)).font(.system(size: 11, design: .monospaced)).foregroundStyle(H.text2)
                .lineLimit(1).truncationMode(.tail)
            Spacer(minLength: 0)
        }
    }

    /// With nothing live, the last changes (the window has the rest).
    private var lastChanges: some View {
        VStack(alignment: .leading, spacing: 0) {
            SectionHead(label: "Last changes")
            ForEach(model.events.suffix(2).reversed()) { e in
                PanelRow(id: "ev:" + e.id.uuidString, panel: panel, height: 28,
                         action: { openUI(e.project.map { "/p/" + DaemonModel.escape($0) + "/activity" } ?? "/activity") }) {
                    if let p = e.project { Text(p).fontWeight(.semibold).lineLimit(1) }
                    Text(e.message).lineLimit(1).truncationMode(.tail)
                    Spacer(minLength: 6)
                    Text(Self.clock(e.time)).font(.system(size: 11, design: .monospaced)).foregroundStyle(H.text2)
                }
            }
        }
    }

    private var sinceRow: some View {
        PanelRow(id: "since", panel: panel, height: 28, action: { openUI("/activity") }) {
            Text("Since you looked")
            Spacer()
            Text("\(model.unseen)").font(.system(size: 12, design: .monospaced))
            Glyph("chevron-right", size: 12, tint: .text2)
        }
    }

    /// A new minor or major (the daemon's judgment): one plain row that
    /// opens What's new, counting while the update downloads. A patch
    /// shows only in the window's Settings.
    private func updateRow(_ version: String) -> some View {
        let v = version.split(separator: ".").prefix(2).joined(separator: ".")
        return PanelRow(id: "update", panel: panel, height: 28, action: { openUI("/whats-new") }) {
            CrescentLogo(disc: H.text, dots: H.displacer).frame(width: 16, height: 11)
            switch updater.phase {
            case .downloading, .extracting, .checking, .installing:
                Text("Getting \(v)")
                Spacer()
                Text("\(Int(updater.progress * 100))%").font(.system(size: 12, design: .monospaced)).foregroundStyle(H.text2)
            case .ready:
                Text("Restart for \(v)")
                Spacer()
            case .failed:
                Text("Update stopped")
                Spacer()
            case .idle:
                Text("Displacer \(v) is out")
                Spacer()
                Text("What's new").font(.system(size: 12)).foregroundStyle(H.text2)
                Glyph("chevron-right", size: 12, tint: .text2)
            }
        }
    }

    private func fleetRow(_ f: DaemonModel.Fleet) -> some View {
        PanelRow(id: "fleet", panel: panel, height: 34, action: { openUI("/machines") }) {
            HStack(spacing: 5) {
                if f.solo {
                    Glyph("h:apple", size: 14, tint: .text2)
                    Text("This Mac").fontWeight(.semibold)
                } else {
                    Glyph("machines", size: 16, tint: .text2)
                    Text("\(f.up)").font(.system(size: 13, weight: .semibold, design: .monospaced))
                    Text("/\(f.of)").font(.system(size: 11, design: .monospaced)).foregroundStyle(H.text2)
                    HStack(spacing: 3) {
                        ForEach(0..<min(f.up, 8), id: \.self) { _ in Circle().fill(H.ok).frame(width: 6, height: 6) }
                        ForEach(0..<min(f.of - f.up, 4), id: \.self) { _ in Glyph("alert", size: 11, tint: .bad) }
                    }
                    .padding(.leading, 4)
                }
            }
            .frame(width: 128, alignment: .leading)
            VStack(spacing: 3) {
                Meter(label: "CPU", free: f.cpuFree, total: f.cpuTotal, unit: "")
                Meter(label: "Mem", free: f.memFree, total: f.memTotal, unit: " GB")
            }
        }
    }

    @ViewBuilder private var projects: some View {
        let (pinned, active) = model.listed
        if !pinned.isEmpty || !active.isEmpty { PanelRule() }
        if !pinned.isEmpty {
            SectionHead(label: "Pinned")
            ForEach(Array(pinned.enumerated()), id: \.element.id) { i, r in projectRow(r, n: i + 1) }
            if !active.isEmpty { SectionHead(label: "Active") }
        }
        ForEach(Array(active.prefix(max(0, 9 - pinned.count)).enumerated()), id: \.element.id) { i, r in
            projectRow(r, n: pinned.count + i + 1)
        }
        let all = model.projectRows.count
        if all > pinned.count + active.count || pinned.count + active.count > 9 {
            PanelRow(id: "all", panel: panel, height: 28, action: { openUI("/projects") }) {
                Glyph("project.iso", size: 16, tint: .text2)
                Text("All projects")
                Spacer()
                Text("\(all)").font(.system(size: 12, design: .monospaced)).foregroundStyle(H.text2)
                Glyph("chevron-right", size: 12, tint: .text2)
            }
        }
    }

    private func projectRow(_ r: DaemonModel.ProjectRow, n: Int) -> some View {
        let id = "pr:" + r.project
        let path = "/p/" + DaemonModel.escape(r.main.name)
        let hovered = panel.hovered == id
        return PanelRow(id: id, panel: panel, height: 28, action: { openUI(path + "/map") }) {
            Glyph("project.iso", size: 16, tint: .text2, surface: Tint(hovered ? 0x2c2e2d : 0x1d1f1e))
            Text(r.project).lineLimit(1)
            Spacer(minLength: 8)
            if hovered {
                IconButton(glyph: "map", help: "Map") { openUI(path + "/map") }
                IconButton(glyph: "activity", help: "Activity") { openUI(path + "/activity") }
            } else {
                switch model.rowEnd(r) {
                case .bad(let k):
                    HStack(spacing: 4) {
                        Glyph("alert", size: 14, tint: .bad)
                        if k > 1 { Text("\(k)").font(.system(size: 12, design: .monospaced)).foregroundStyle(H.bad) }
                    }
                case .live: Trail(color: H.displacer, animated: false)
                case .count(let c): Text("\(c)").font(.system(size: 12, design: .monospaced)).foregroundStyle(H.text2)
                case .none: EmptyView()
                }
            }
            if n <= 9 {
                Text("⌘\(n)").font(.system(size: 12)).foregroundStyle(H.text2).frame(width: 26, alignment: .trailing)
                    .background(Shortcut(key: KeyEquivalent(Character("\(n)"))) { openUI(path + "/map") })
            }
        }
        .contextMenu { projectMenu(r) }
    }

    /// A project's right-click menu: the team's base or one's own, and each
    /// shared database's server, through `displacer team own|share`.
    @ViewBuilder
    private func projectMenu(_ r: DaemonModel.ProjectRow) -> some View {
        let b = r.main
        let s = model.summaries[b.name]
        if let t = s?.team {
            Text("Team \(t.team)'s base on \(t.node)" + (t.sha.map { " · main @ " + String($0.prefix(7)) } ?? ""))
            Button("Run My Own Base") { model.setOwnBase(b.name, own: true) }
            Divider()
        } else if s?.ownBase == true {
            Text("Your own base")
            Button("Use the Team's Base") { model.setOwnBase(b.name, own: false) }
            Divider()
        }
        ForEach(s?.shared ?? [], id: \.self) { svc in
            Button("\(svc): Use My Own Server") { model.setOwnServer(b.name, service: svc, own: true) }
        }
        ForEach(s?.own ?? [], id: \.self) { svc in
            Button("\(svc): Back to the Team's Server") { model.setOwnServer(b.name, service: svc, own: false) }
        }
        if !(s?.shared ?? []).isEmpty || !(s?.own ?? []).isEmpty { Divider() }
        Button("Open \(r.project)") { openUI("/p/" + DaemonModel.escape(b.name) + "/map") }
    }

    // MARK: down

    private var down: some View {
        let crashed = reach.log.unfinished && !model.stopRequested
        let snap = model.snapshot
        let at = model.goneAt ?? reach.log.modified ?? snap?.at
        let containers = snap.map { s in ([s.info.node] + s.info.machines.map(\.name)).compactMap { s.machines[$0]?.containers }.reduce(0, +) } ?? 0
        let starting = model.startedAt != nil || model.busy != nil
        return VStack(spacing: 6) {
            if starting {
                Trail(color: H.displacer).scaleEffect(1.4).frame(height: 28).padding(.bottom, 4)
            } else {
                Glyph("unreachable", size: 28, tint: .text2).padding(.bottom, 4)
            }
            Text(starting ? "Starting Displacer" : "Displacer isn’t running").font(.system(size: 14, weight: .semibold))
            if !starting, let at {
                (Text(crashed ? "Quit unexpectedly at " : "Stopped at ") + Text(Self.clock(at)).font(.system(size: 11, design: .monospaced)))
                    .font(.system(size: 12)).foregroundStyle(H.text2)
                if crashed && containers > 0 {
                    (Text("\(containers)").font(.system(size: 11, design: .monospaced)) + Text(" containers still up"))
                        .font(.system(size: 12)).foregroundStyle(H.text2)
                }
            } else if !starting {
                Text("Projects come back when it starts.").font(.system(size: 12)).foregroundStyle(H.text2)
            }
            Button { model.startDaemon() } label: {
                HStack(spacing: 8) {
                    Text(model.busy ?? "Start Displacer").fontWeight(.semibold)
                    Text("↩").font(.system(size: 12))
                }
                .foregroundStyle(H.btnPriText)
                .padding(.horizontal, 14)
                .frame(height: 28)
                .background(RoundedRectangle(cornerRadius: 6).fill(H.btnPri.opacity(starting ? 0.6 : 1)))
            }
            .buttonStyle(.plain)
            .keyboardShortcut(.defaultAction)
            .disabled(starting)
            .padding(.top, 10)
            if crashed && !starting {
                Button("Crash report") { openUI(nil) }
                    .buttonStyle(.plain)
                    .font(.system(size: 12))
                    .foregroundStyle(H.text2)
                    .underline()
                    .padding(.top, 2)
            }
            if let e = model.lastError {
                Text(e).font(.system(size: 12)).foregroundStyle(H.bad).multilineTextAlignment(.center).lineLimit(3)
            }
        }
        .multilineTextAlignment(.center)
        .frame(maxWidth: .infinity)
        .padding(.horizontal, 16)
        .padding(.top, 18)
        .padding(.bottom, 16)
        .task { await reach.reload() }
    }

    // MARK: menu

    /// The menu's items. With machines in the team it offers going offline
    /// (every project and worktree to this Mac, with its data from the
    /// servers that answer) or back online, whichever applies now.
    private func menu(down: Bool) -> some View {
        VStack(spacing: 0) {
            if !down, !(model.info?.machines.isEmpty ?? true) {
                if model.isOffline {
                    actionItem("online", "Go online", hint: "back to its servers") {
                        if confirm("Go online?", "Every project and worktree moves back to its servers, with its data from this Mac.", "Go Online") {
                            model.goOnline()
                        }
                    }
                } else {
                    actionItem("offline", "Go offline", hint: "everything to this Mac") {
                        if confirm("Go offline?", "Every project and worktree moves to this Mac, with its data from the servers that answer.", "Go Offline") {
                            model.goOffline()
                        }
                    }
                }
                PanelRule()
            }
            if !down {
                menuItem("open", "Open Displacer", key: "o") { openUI(nil) }
            }
            menuItem("settings", "Settings…", key: ",") { openUI("/settings") }
            menuItem("quit", "Quit Displacer", key: "q") { AppQuit.all() }
        }
    }

    /// Asks before a move that touches every project: Cancel is the default,
    /// so a stray click or Return does nothing.
    private func confirm(_ title: String, _ detail: String, _ verb: String) -> Bool {
        let alert = NSAlert()
        alert.messageText = title
        alert.informativeText = detail
        alert.addButton(withTitle: "Cancel").keyEquivalent = "\r"
        alert.addButton(withTitle: verb).keyEquivalent = ""
        NSApp.activate()
        return alert.runModal() == .alertSecondButtonReturn
    }

    /// A menu row that runs a CLI action: greyed while another one runs.
    private func actionItem(_ id: String, _ title: String, hint: String, action: @escaping () -> Void) -> some View {
        let enabled = model.busy == nil
        return PanelRow(id: "mi:" + id, panel: panel, height: 28, action: { if enabled { action() } }) {
            Text(title).foregroundStyle(enabled ? H.text : H.text2)
            Spacer()
            Text(hint).font(.system(size: 12)).foregroundStyle(H.text2)
        }
    }

    private func menuItem(_ id: String, _ title: String, key: Character, action: @escaping () -> Void) -> some View {
        PanelRow(id: "mi:" + id, panel: panel, height: 28, action: action) {
            Text(title)
            Spacer()
            Text("⌘" + String(key).uppercased()).font(.system(size: 12)).foregroundStyle(H.text2)
        }
        .background(Shortcut(key: KeyEquivalent(key), action: action))
    }

    /// A time of day as "HH:mm".
    static func clock(_ d: Date) -> String {
        let f = DateFormatter()
        f.dateFormat = "HH:mm"
        return f.string(from: d)
    }

    /// An RFC 3339 time as "HH:mm", or "" when it doesn't parse.
    static func clock(_ s: String) -> String {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        if let d = f.date(from: s) { return clock(d) }
        f.formatOptions = [.withInternetDateTime]
        return f.date(from: s).map(clock) ?? ""
    }
}

// MARK: - parts

/// A full-width row that highlights under the pointer, as menu items do:
/// inset 6 pt, 8 pt inside, 6 pt corners.
private struct PanelRow<C: View>: View {
    let id: String
    let panel: PanelState
    var height: CGFloat?
    var hover: Color = H.popHover
    let action: () -> Void
    @ViewBuilder let content: C

    var body: some View {
        HStack(spacing: 8) { content }
            .frame(height: height)
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.horizontal, 8)
            .contentShape(Rectangle())
            .background(RoundedRectangle(cornerRadius: 6).fill(panel.hovered == id ? hover : .clear))
            .padding(.horizontal, 6)
            .onHover { inside in
                if inside { panel.hovered = id } else if panel.hovered == id { panel.hovered = nil }
            }
            .onTapGesture(perform: action)
    }
}

/// A hairline between the panel's sections.
private struct PanelRule: View {
    var body: some View { H.popRule.frame(height: 1).padding(.horizontal, 12).padding(.vertical, 6) }
}

/// A section's label, with an optional count.
private struct SectionHead: View {
    let label: String
    var count = ""
    var body: some View {
        HStack(spacing: 6) {
            Text(label).font(.system(size: 12, weight: .semibold))
            if !count.isEmpty { Text(count).font(.system(size: 11, design: .monospaced)) }
            Spacer()
        }
        .foregroundStyle(H.text2)
        .frame(height: 24)
        .padding(.top, 4)
        .padding(.horizontal, 14)
    }
}

/// A coding agent's (or a project's) mark on a keycap tile.
private struct AgentTile: View {
    let glyph: String
    let size: CGFloat
    var body: some View {
        Glyph(glyph, size: size * 0.58, tint: .text, surface: Tint(0x2a2c2b))
            .frame(width: size, height: size)
            .background(RoundedRectangle(cornerRadius: size / 4).fill(H.chip))
            .overlay(RoundedRectangle(cornerRadius: size / 4).stroke(H.chipEdge, lineWidth: 1))
    }
}

/// A capacity meter: label, used bar, free of total.
private struct Meter: View {
    let label: String
    let free: Double
    let total: Double
    let unit: String

    var body: some View {
        HStack(spacing: 6) {
            Text(label).frame(width: 26, alignment: .leading)
            GeometryReader { g in
                ZStack(alignment: .leading) {
                    Capsule().fill(H.popTrack)
                    Capsule().fill(H.fill).frame(width: total > 0 ? g.size.width * (1 - free / total) : 0)
                }
            }
            .frame(height: 4)
            Group {
                if total > 0 {
                    Text(Self.num(free)).foregroundStyle(H.text).fontWeight(.medium) + Text("/" + Self.num(total) + unit)
                } else {
                    Text("—")
                }
            }
            .frame(width: 84, alignment: .trailing)
        }
        .font(.system(size: 11, design: .monospaced))
        .foregroundStyle(H.text2)
    }

    static func num(_ v: Double) -> String {
        v >= 10 || v == v.rounded() ? String(Int(v.rounded())) : String(format: "%.1f", v)
    }
}

/// A row's small action: an icon on the selected row.
private struct IconButton: View {
    let glyph: String
    let help: String
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Glyph(glyph, size: 14, tint: .text, surface: Tint(0x2c2e2d))
                .frame(width: 24, height: 22)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help(help)
        .accessibilityLabel(help)
    }
}

/// The small outlined button on a problem.
private struct PanelButton: View {
    let title: String
    let action: () -> Void
    init(_ title: String, action: @escaping () -> Void) { self.title = title; self.action = action }

    var body: some View {
        Button(action: action) {
            Text(title).font(.system(size: 12))
                .foregroundStyle(H.text)
                .padding(.horizontal, 10).frame(height: 24)
                .background(RoundedRectangle(cornerRadius: 6).fill(Color(hex: 0x3d3434)))
                .overlay(RoundedRectangle(cornerRadius: 6).stroke(H.mid, lineWidth: 1))
        }
        .buttonStyle(.plain)
    }
}

/// A hidden button carrying a ⌘ key equivalent for the panel.
private struct Shortcut: View {
    let key: KeyEquivalent
    let action: () -> Void
    var body: some View {
        Button("", action: action).keyboardShortcut(key, modifiers: .command).opacity(0).allowsHitTesting(false)
            .accessibilityHidden(true)
    }
}

/// Hands over the window a view is in, once it is in one.
private struct WindowFinder: NSViewRepresentable {
    let found: (NSWindow) -> Void
    func makeNSView(context: Context) -> NSView {
        let v = NSView()
        DispatchQueue.main.async { if let w = v.window { found(w) } }
        return v
    }
    func updateNSView(_ v: NSView, context: Context) {
        if let w = v.window { DispatchQueue.main.async { found(w) } }
    }
}
