import AppKit
import SwiftUI

/// The window's own screen when the UI can't be shown: the daemon down,
/// starting, crashed, on an older build, Docker unreachable, or the page
/// failing to load. It's drawn natively, since the UI it stands in for
/// needs the daemon.
struct UnreachableView: View {
    let state: Unreachable
    let model: DaemonModel
    let reach: Reachability
    let loginItem: LoginItem
    let retry: () -> Void
    private var detailsOpen: Bool { reach.detailsOpen }

    /// For the shot harness: no scroll view or window strip, which
    /// ImageRenderer can't draw; the size is given.
    var still: CGSize?

    var body: some View {
        Group {
            if let still {
                column(still).frame(width: still.width, height: still.height, alignment: .top)
            } else {
                GeometryReader { geo in
                    ScrollView { column(geo.size) }
                }
            }
        }
        .font(.system(size: 13))
        .foregroundStyle(H.wText)
        .backgroundPreferenceValue(ColumnBoundsKey.self) { b in ZStack { H.page; accent(b) } }
        .overlay(alignment: .top) { TitleBand(drag: still == nil) }
        .task(id: model.info?.pid) { await reach.reload() }
        .task(id: model.goneAt) { await reach.reload() }
    }

    /// Starting and not running speak in the poster voice: a large title
    /// beside the live indicator, every row under it indented to the title.
    private var poster: Bool {
        switch state {
        case .down, .starting: true
        default: false
        }
    }

    private var lead: CGFloat { poster ? posterLead : 56 }

    private func column(_ size: CGSize) -> some View {
        let width = min(680, size.width - 64)
        return VStack(alignment: .leading, spacing: 0) {
            content(width)
        }
        .environment(\.unreachableLead, lead)
        .frame(width: width, alignment: .leading)
        .anchorPreference(key: ColumnBoundsKey.self, value: .bounds) { $0 }
        .padding(.top, size.height >= 760 ? 104 : 52)
        .padding(.bottom, 48)
        .frame(maxWidth: .infinity)
    }

    /// The poster states' halftone accent, meeting the window's bottom and
    /// right edges behind the rows: tangerine while it starts, bone while
    /// it is down. It keeps clear of the column it is given.
    @ViewBuilder private func accent(_ column: Anchor<CGRect>?) -> some View {
        switch state {
        case .starting: Accent(name: "starting", live: true, column: column)
        case .down: Accent(name: "stopped", live: false, column: column)
        default: EmptyView()
        }
    }

    @ViewBuilder private func content(_ width: CGFloat) -> some View {
        switch state {
        case .down: down(width)
        case .starting: starting(width)
        case .crashed: crashed
        case .version(let d, let b): version(daemon: d, binary: b)
        case .docker(let e): docker(e)
        case .web(let p): web(p)
        }
    }

    // MARK: states

    private func down(_ width: CGFloat) -> some View {
        let snap = model.snapshot
        let stopped = model.goneAt ?? reach.log.stoppedAt ?? snap?.at
        let line = (stopped.map { "Stopped at \(Self.clock($0)). " } ?? "") + "Projects come back when it starts."
        return VStack(alignment: .leading, spacing: 0) {
            PosterHead(indicator: PosterMark(disc: H.wText2, dots: H.wText2.opacity(0.6), live: false),
                       title: "Displacer isn’t running", line: Text(line), width: width)
            Actions {
                UButton(model.busy ?? "Start Displacer", primary: true, kbd: "↩", disabled: model.busy != nil) { model.startDaemon() }
                    .keyboardShortcut(.defaultAction)
                UButton("Show Log") { showLog() }
                Spacer()
                CheckRow(on: loginItem.enabled, label: "Start at login") { loginItem.set(!loginItem.enabled) }
            }
            errorLine
            if let snap, !snap.info.projects.isEmpty { projects(snap) }
            details(rows: [
                ("Socket", Locator.socketPath, "not listening", nil),
                ("Log", Locator.daemonLog.path, nil, ("Show in Finder", showLog)),
                ("Binary", Locator.binary?.path ?? "not found", reach.binary.map(BinaryVersion.short), nil),
                ("Start", "displacer daemon start", nil, ("Copy", { Self.copy("displacer daemon start") })),
            ])
        }
    }

    private func starting(_ width: CGFloat) -> some View {
        let since = model.startedAt ?? Date()
        return VStack(alignment: .leading, spacing: 0) {
            PosterHead(indicator: PosterMark(disc: H.wText, dots: H.wDisplacer, live: true), title: "Starting Displacer",
                       line: TimelineView(.periodic(from: since, by: 1)) { ctx in
                           Text("\(max(0, Int(ctx.date.timeIntervalSince(since)))) s")
                       }, width: width)
            Actions { UButton("Show Log") { showLog() } }
            VStack(spacing: 0) {
                step("docker", "Docker", detail: Text(Self.dockerHost).font(H.mono), glyph: "h:docker")
                step("socket", "Socket", detail: Text(Self.tilde(Locator.socketPath)).font(H.mono))
                step("projects", "Projects", detail: projectsProgress)
                step("links", "Links", detail: linksProgress)
                step("web", "Window", detail: Text("projects, machines and activity").foregroundStyle(H.wText2))
            }
            .overlay(alignment: .top) { Rule() }
            .padding(.top, 34)
            .padding(.leading, lead)
        }
    }

    private var crashed: some View {
        let log = reach.log
        let snap = model.snapshot
        let at = model.goneAt ?? log.modified ?? snap?.at ?? Date()
        var line = Self.clock(at)
        if let s = log.startedAt { line += " · up " + Self.span(at.timeIntervalSince(s)) }
        return VStack(alignment: .leading, spacing: 0) {
            Head(glyph: AnyView(Glyph("alert", size: 22, tint: .bad, surface: Self.surface)), title: "Displacer quit unexpectedly",
                 line: Text(line), bad: true)
            if let e = log.error {
                VStack(alignment: .leading, spacing: 0) {
                    Text(e).foregroundStyle(H.wText)
                    if let w = log.errorWhere { Text(w).foregroundStyle(H.wText2) }
                }
                .font(.system(size: 12, design: .monospaced))
                .lineSpacing(4)
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, 12).padding(.vertical, 10)
                .background(RoundedRectangle(cornerRadius: 8).fill(H.wKoFill))
                .overlay(RoundedRectangle(cornerRadius: 8).stroke(H.wKoEdge, lineWidth: 1))
                .padding(.top, 22).padding(.leading, lead)
            }
            Actions {
                UButton(model.busy ?? "Restart Displacer", primary: true, kbd: "↩", disabled: model.busy != nil) { model.startDaemon() }
                    .keyboardShortcut(.defaultAction)
                UButton("Show Log") { showLog() }
            }
            errorLine
            if let snap { stillRunning(snap) }
            details(rows: [
                ("Exit", log.error == nil ? "no stop logged" : "panic", Self.clock(at), nil),
                ("Socket", Locator.socketPath, "stale, removed on start", nil),
                ("Log", Locator.daemonLog.path, nil, ("Show in Finder", showLog)),
                ("Start", "displacer daemon start", nil, ("Copy", { Self.copy("displacer daemon start") })),
            ])
        }
    }

    private func version(daemon: String, binary: String) -> some View {
        let d = BinaryVersion.short(daemon), b = BinaryVersion.short(binary)
        let n = model.info?.projects.count ?? 0
        return VStack(alignment: .leading, spacing: 0) {
            Head(glyph: AnyView(Glyph("restart", size: 22, tint: .text2, surface: Self.surface)), title: "Displacer was updated",
                 line: Text("The daemon still runs ") + Text(d).foregroundStyle(H.wText).fontWeight(.medium)
                    + Text("; this app’s displacer is ") + Text(b).foregroundStyle(H.wText).fontWeight(.medium) + Text("."))
            Actions {
                UButton(model.busy ?? "Restart on \(b)", primary: true, kbd: "↩", disabled: model.busy != nil) { model.restartDaemon() }
                    .keyboardShortcut(.defaultAction)
                UButton("Later") { reach.laterPID = model.info?.pid }
                Spacer()
                if n > 0 { Text(n == 1 ? "1 project restarts" : "\(n) projects restart").font(.system(size: 12)).foregroundStyle(H.wText2) }
            }
            errorLine
            Section(title: "Builds", count: "2") {
                buildRow("app", "Displacer.app", binary, note: "this app")
                buildRow("this-mac", "daemon", daemon, note: nil, differs: true)
            }
            details(rows: [
                ("Socket", Locator.socketPath, model.info.map { "pid \($0.pid)" }, nil),
                ("Log", Locator.daemonLog.path, nil, ("Show in Finder", showLog)),
                ("Binary", Locator.binary?.path ?? "not found", b, nil),
                ("Restart", "displacer daemon stop && displacer daemon start", nil, ("Copy", { Self.copy("displacer daemon stop && displacer daemon start") })),
            ])
        }
    }

    private func docker(_ err: String) -> some View {
        let engine = Self.engine
        let running = model.info != nil
        var line = engine.name
        if let s = model.snapshot?.at, running { line += " · since " + Self.clock(s) }
        line += running ? " · Displacer is running" : " · Displacer can’t start without it"
        return VStack(alignment: .leading, spacing: 0) {
            Head(glyph: AnyView(Glyph("h:docker", size: 24, tint: .bad, surface: Self.surface)), title: "Docker isn’t reachable",
                 line: Text(line), bad: true)
            Actions {
                UButton("Open \(engine.name)", primary: true, kbd: "↩") { Self.openEngine(engine) }
                    .keyboardShortcut(.defaultAction)
                UButton("Retry") { if running { Task { await model.refreshStats() } } else { model.startDaemon() } }
            }
            if let snap = model.snapshot { affected(snap) }
            details(rows: [
                ("Docker host", Self.dockerHost, nil, nil),
                ("Last error", err, nil, nil),
                ("Log", Locator.daemonLog.path, nil, ("Show in Finder", showLog)),
                ("Check", "docker info", nil, ("Copy", { Self.copy("docker info") })),
            ])
        }
    }

    private func web(_ problem: String) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            Head(glyph: AnyView(Glyph("web", size: 22, tint: .text2, surface: Self.surface)), title: "The window couldn’t load Displacer",
                 line: Text(problem))
            Actions {
                UButton("Try Again", primary: true, kbd: "↩") { retry() }.keyboardShortcut(.defaultAction)
                UButton("Show Log") { showLog() }
            }
            details(rows: [
                ("Socket", Locator.socketPath, model.info.map { "pid \($0.pid)" }, nil),
                ("Log", Locator.daemonLog.path, nil, ("Show in Finder", showLog)),
            ])
        }
    }

    // MARK: parts

    /// The last error of a start or stop, under the buttons.
    @ViewBuilder private var errorLine: some View {
        if let e = model.lastError {
            Text(e).font(.system(size: 12)).foregroundStyle(H.wBad).lineLimit(3)
                .padding(.top, 10).padding(.leading, lead)
        }
    }

    /// The projects that come back on start, as of the last snapshot.
    private func projects(_ snap: Snapshot) -> some View {
        let groups = Self.groups(snap.info)
        return Section(title: "Projects", count: "\(groups.count)") {
            ForEach(groups, id: \.project) { g in
                let base = g.instances.first { $0.instance == "base" }
                let wts = g.instances.filter { $0.instance != "base" }
                let services = base.flatMap { snap.summaries[$0.name]?.up }
                HStack(spacing: 10) {
                    Glyph("project.iso", size: 16, tint: .text2, surface: Self.surface)
                    Text(g.project).fontWeight(.medium).lineLimit(1).frame(width: 120, alignment: .leading)
                    Text(Self.machines(g.instances).joined(separator: " · ")).foregroundStyle(H.wText2).lineLimit(1)
                    Spacer(minLength: 8)
                    if !wts.isEmpty {
                        Cells(active: wts.filter { $0.state == "up" }.count, total: wts.count).frame(width: 92, alignment: .leading)
                    }
                    (Text(services.map(String.init) ?? "—").foregroundStyle(H.wText).fontWeight(.medium)
                        + Text(" services").foregroundStyle(H.wText2))
                        .font(.system(size: 12)).frame(width: 84, alignment: .trailing)
                }
                .frame(minHeight: 32)
                .overlay(alignment: .bottom) { Rule() }
            }
        }
    }

    /// What kept running after a crash: every machine, as last seen.
    private func stillRunning(_ snap: Snapshot) -> some View {
        let names = [snap.info.node] + snap.info.machines.map(\.name)
        let total = names.compactMap { snap.machines[$0]?.containers }.reduce(0, +)
        return Section(title: "Still running", count: total > 0 ? "\(total)" : "", when: Self.clock(snap.at)) {
            machineRow(glyph: "h:apple", name: "This Mac", detail: Self.containers(snap.machines[snap.info.node]),
                       state: Text("on localhost").foregroundStyle(H.wText2))
            ForEach(snap.info.machines) { a in
                machineRow(glyph: "h:linux", name: a.name, detail: Self.containers(snap.machines[a.name]),
                           state: HStack(spacing: 6) { Glyph("unreachable", size: 13, tint: .text2, surface: Self.surface); Text("no route") }
                            .foregroundStyle(H.wText2))
            }
        }
    }

    /// What Docker being down breaks: this Mac's services, and moves here.
    private func affected(_ snap: Snapshot) -> some View {
        let local = snap.info.projects.filter { $0.remote == nil || $0.remote == "" }.count
        return Section(title: "Affected", count: "", when: Self.clock(snap.at)) {
            machineRow(glyph: "h:apple", name: "This Mac", detail: Text(local == 1 ? "1 instance" : "\(local) instances"),
                       state: Dot(text: "stopped", color: H.wBad, textColor: H.wBad))
            ForEach(snap.info.machines) { a in
                machineRow(glyph: "h:linux", name: a.name, detail: Self.containers(snap.machines[a.name]),
                           state: a.connected ? AnyView(Dot(text: "running", color: H.wOk, textColor: H.wText2))
                                              : AnyView(Text("unreachable").foregroundStyle(H.wText2)))
            }
            machineRow(glyph: "move", name: "Placing here", detail: Text("moves to or from This Mac"),
                       state: Text("unavailable").foregroundStyle(H.wBad))
        }
    }

    private func machineRow<S: View>(glyph: String, name: String, detail: Text, state: S) -> some View {
        HStack(spacing: 10) {
            Glyph(glyph, size: 15, tint: .text2, surface: Self.surface).frame(width: 18)
            Text(name).fontWeight(.medium).lineLimit(1).frame(width: 96, alignment: .leading)
            detail.foregroundStyle(H.wText2).lineLimit(1)
            Spacer(minLength: 8)
            state.frame(minWidth: 120, alignment: .trailing)
        }
        .frame(minHeight: 32)
        .overlay(alignment: .bottom) { Rule() }
    }

    private func buildRow(_ glyph: String, _ name: String, _ v: String, note: String?, differs: Bool = false) -> some View {
        HStack(spacing: 10) {
            Glyph(glyph, size: 15, tint: .text2, surface: Self.surface).frame(width: 18)
            Text(name).fontWeight(.medium).frame(width: 120, alignment: .leading)
            Text(v).font(H.mono).foregroundStyle(H.wText).lineLimit(1).truncationMode(.tail)
            Spacer(minLength: 8)
            if differs {
                HStack(spacing: 6) { Glyph("alert", size: 13, tint: .text2, surface: Self.surface); Text("differs") }
            } else if let note {
                Text(note).foregroundStyle(H.wText2)
            }
        }
        .frame(minHeight: 32)
        .overlay(alignment: .bottom) { Rule() }
    }

    private func step(_ key: String, _ name: String, detail: some View, glyph: String? = nil) -> some View {
        let order = ["docker", "socket", "projects", "links", "web"]
        let done = model.startSteps[key]
        let current = done == nil && order.prefix { $0 != key }.allSatisfy { model.startSteps[$0] != nil }
        let since = model.startedAt ?? Date()
        return HStack(spacing: 0) {
            Group {
                if done != nil {
                    Glyph("check", size: 14, tint: .text2, surface: Self.surface)
                } else {
                    Circle().stroke(current ? H.wDisplacer : H.wMid, lineWidth: current ? 1.5 : 1).frame(width: 7, height: 7).padding(.leading, 3)
                }
            }
            .frame(width: 22, alignment: .leading)
            HStack(spacing: 6) {
                if let glyph { Glyph(glyph, size: 14, tint: .text2, surface: Self.surface) }
                Text(name).fontWeight(done != nil || current ? .medium : .regular)
                    .foregroundStyle(current ? H.wDisplacer : done != nil ? H.wText : H.wText2)
            }
            .frame(width: 104, alignment: .leading)
            detail.foregroundStyle(H.wText2).lineLimit(1)
            Spacer(minLength: 8)
            Text(done.map { Self.elapsed($0.timeIntervalSince(since)) } ?? "")
                .font(H.mono).foregroundStyle(H.wText2).frame(width: 64, alignment: .trailing)
        }
        .frame(minHeight: 32)
        .overlay(alignment: .bottom) { Rule() }
    }

    private var projectsProgress: some View {
        let ps = model.info?.projects ?? model.snapshot?.info.projects ?? []
        let up = ps.filter { $0.state == "up" }
        let now = ps.first { $0.state == "starting" }
        return HStack(spacing: 6) {
            ForEach(Array(Set(up.map(\.project))).sorted().prefix(4), id: \.self) { Text($0).foregroundStyle(H.wText) }
            if let now { Text(now.project).foregroundStyle(H.wDisplacer) }
            if !ps.isEmpty { Text("\(up.count) of \(ps.count)") }
        }
    }

    private var linksProgress: some View {
        let agents = (model.info ?? model.snapshot?.info)?.machines ?? []
        return HStack(spacing: 10) {
            if agents.isEmpty { Text("no servers") }
            ForEach(agents.prefix(5)) { a in
                HStack(spacing: 5) {
                    Glyph("h:linux", size: 12, tint: .text2, surface: Self.surface)
                    Text(a.name).foregroundStyle(a.connected ? H.wText : H.wText2)
                }
            }
        }
    }

    /// Settings shown on demand: a disclosure of key–value rows and the
    /// log's last lines.
    private func details(rows: [(String, String, String?, (String, () -> Void)?)]) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            Button {
                withAnimation(.easeOut(duration: 0.15)) { reach.detailsOpen.toggle() }
            } label: {
                HStack(spacing: 6) {
                    Glyph("chevron-right", size: 12, tint: .text2, surface: Self.surface)
                        .rotationEffect(.degrees(detailsOpen ? 90 : 0))
                    Text("Details").fontWeight(.semibold)
                }
                .frame(height: 24)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            if detailsOpen {
                VStack(spacing: 0) {
                    ForEach(rows.indices, id: \.self) { i in
                        let r = rows[i]
                        HStack(spacing: 12) {
                            Text(r.0).foregroundStyle(H.wText2).frame(width: 96, alignment: .leading)
                            (Text(r.1).foregroundStyle(H.wText) + Text(r.2.map { " · " + $0 } ?? "").foregroundStyle(H.wText2))
                                .font(H.mono).lineLimit(1).truncationMode(.middle)
                                .textSelection(.enabled)
                            Spacer(minLength: 8)
                            if let a = r.3 { SmallButton(a.0, done: reach.copied == r.1) { a.1(); if a.0 == "Copy" { reach.copied(r.1) } } }
                        }
                        .frame(minHeight: 30)
                        .overlay(alignment: .bottom) { Rule() }
                    }
                }
                .overlay(alignment: .top) { Rule() }
                .padding(.top, 8)
                if !reach.log.tail.isEmpty {
                    Text(reach.log.tail.joined(separator: "\n"))
                        .font(.system(size: 11.5, design: .monospaced))
                        .lineSpacing(5)
                        .foregroundStyle(H.wText2)
                        .textSelection(.enabled)
                        .lineLimit(nil)
                        .fixedSize(horizontal: false, vertical: true)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(.horizontal, 12).padding(.vertical, 8)
                        .background(RoundedRectangle(cornerRadius: 8).fill(H.wPanel))
                        .overlay(RoundedRectangle(cornerRadius: 8).stroke(H.wEdge, lineWidth: 1))
                        .padding(.top, 12)
                        .accessibilityLabel("daemon.log, last lines")
                }
            }
        }
        .padding(.top, 32)
        .padding(.leading, lead)
    }

    private func showLog() {
        NSWorkspace.shared.activateFileViewerSelecting([Locator.daemonLog])
    }

    // MARK: helpers

    static let surface = Tint(dark: 0x0f100f, light: 0xf0f0f0)

    /// A project and its instances.
    struct Group_ { let project: String; let instances: [DaemonInfo.Project] }

    /// The info's instances grouped by project, in the daemon's order.
    static func groups(_ info: DaemonInfo) -> [Group_] {
        var order: [String] = []
        var by: [String: [DaemonInfo.Project]] = [:]
        for p in info.projects {
            if by[p.project] == nil { order.append(p.project) }
            by[p.project, default: []].append(p)
        }
        return order.map { Group_(project: $0, instances: by[$0] ?? []) }
    }

    /// Where an instance's services run: this Mac, and the remote it uses.
    static func machines(_ ps: [DaemonInfo.Project]) -> [String] {
        var out = ["This Mac"]
        for p in ps { if let r = p.remote, !r.isEmpty, !out.contains(r) { out.append(r) } }
        return out
    }

    /// "N containers" from a sample, or a dash without one.
    static func containers(_ s: DaemonStats.Machine.Sample?) -> Text {
        guard let n = s?.containers else { return Text("—") }
        return Text(n == 1 ? "1 container" : "\(n) containers")
    }

    /// A time as "HH:mm" today, with the day and month before that.
    static func clock(_ d: Date) -> String {
        let f = DateFormatter()
        f.dateFormat = Calendar.current.isDateInToday(d) ? "HH:mm" : "d MMM HH:mm"
        return f.string(from: d)
    }

    /// A long span, to the minute: "12 m", "3 h 5 m", "2 d 4 h".
    static func span(_ t: TimeInterval) -> String {
        let m = Int(t / 60)
        if m < 60 { return "\(max(m, 0)) m" }
        if m < 60 * 24 { return "\(m / 60) h \(m % 60) m" }
        return "\(m / 1440) d \(m / 60 % 24) h"
    }

    /// A short span: milliseconds under a second, else tenths of a second.
    static func elapsed(_ t: TimeInterval) -> String {
        t < 1 ? "\(Int((t * 1000).rounded())) ms" : String(format: "%.1f s", t)
    }

    /// A path with the home directory written as ~.
    static func tilde(_ p: String) -> String {
        let home = FileManager.default.homeDirectoryForCurrentUser.path
        return p.hasPrefix(home) ? "~" + p.dropFirst(home.count) : p
    }

    /// The Docker socket the daemon would use: `DOCKER_HOST`, else
    /// OrbStack's socket when there is one, else the default.
    static var dockerHost: String {
        if let h = ProcessInfo.processInfo.environment["DOCKER_HOST"], !h.isEmpty { return h }
        let orb = FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent(".orbstack/run/docker.sock")
        if FileManager.default.fileExists(atPath: orb.path) { return "unix://" + tilde(orb.path) }
        return "unix:///var/run/docker.sock"
    }

    /// A Docker engine app: its name and bundle ID.
    struct Engine { let name: String; let bundle: String }

    /// The Docker engine this Mac has: OrbStack, else Docker Desktop.
    static var engine: Engine {
        let orb = Engine(name: "OrbStack", bundle: "dev.kdrag0n.MacVirt")
        if NSWorkspace.shared.urlForApplication(withBundleIdentifier: orb.bundle) != nil { return orb }
        return Engine(name: "Docker", bundle: "com.docker.docker")
    }

    static func openEngine(_ e: Engine) {
        guard let url = NSWorkspace.shared.urlForApplication(withBundleIdentifier: e.bundle) else { return }
        NSWorkspace.shared.openApplication(at: url, configuration: NSWorkspace.OpenConfiguration())
    }

    /// Puts `s` on the pasteboard.
    static func copy(_ s: String) {
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(s, forType: .string)
    }
}

// MARK: - pieces

/// The 40 pt band the traffic lights sit in: the mark and "Displacer", and a
/// strip that moves the window, as a title bar would.
private struct TitleBand: View {
    var drag = true
    var body: some View {
        ZStack(alignment: .leading) {
            if drag { WindowDragStrip() }
            HStack(spacing: 7) {
                CrescentLogo(disc: H.wText, dots: H.wDisplacer).frame(width: 18, height: 13)
                Text("Displacer").font(.system(size: 13, weight: .semibold))
            }
            .padding(.leading, 84)
            .allowsHitTesting(false)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .frame(height: 40)
    }
}

/// A state's head: one glyph in a box, a title, at most one short line.
private struct Head: View {
    let glyph: AnyView
    let title: String
    let line: Text
    var bad = false

    var body: some View {
        HStack(alignment: .top, spacing: 16) {
            glyph
                .frame(width: 40, height: 40)
                .overlay(RoundedRectangle(cornerRadius: 10).stroke(bad ? H.wKoEdge : H.wEdge3.opacity(0.45), lineWidth: 1))
            VStack(alignment: .leading, spacing: 2) {
                Text(title).font(.system(size: 20, weight: .semibold)).padding(.top, 1)
                line.font(.system(size: 13)).foregroundStyle(H.wText2).lineLimit(2)
            }
        }
    }
}

/// The poster head's indicator width and its gap: what every row under the
/// head is indented by, so they line up with the title.
private let posterLead: CGFloat = 76 + 22

/// The poster states' head: the live indicator at four times its size beside the title as a poster line,
/// and the one short line under the title. The title is 64 pt in a
/// 680 pt column and shrinks with a narrower one.
private struct PosterHead<I: View, L: View>: View {
    let indicator: I
    let title: String
    let line: L
    let width: CGFloat

    static var lead: CGFloat { posterLead }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(alignment: .center, spacing: 22) {
                indicator.frame(width: 76, height: 48)
                PosterLine(text: title, size: min(64, max(32, (width - Self.lead) * 0.11)))
            }
            line.font(.system(size: 13)).foregroundStyle(H.wText2).lineLimit(2)
                .padding(.leading, Self.lead)
        }
        .padding(.top, 31)
    }
}

/// The brand mark beside a poster head: the Crescent, its disc in ink and
/// its afterimage in the accent. While Displacer starts the afterimage
/// breathes, unless the person asked for reduced motion or this is a still.
private struct PosterMark: View {
    let disc: Color
    let dots: Color
    let live: Bool
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.stillFrame) private var still

    var body: some View {
        let moving = live && !reduceMotion && !still
        TimelineView(.animation(minimumInterval: 1 / 30, paused: !moving)) { ctx in
            let t = ctx.date.timeIntervalSinceReferenceDate
            let a = moving ? 0.55 + 0.45 * (0.5 + 0.5 * cos(t * 2 * .pi / 1.6)) : 1
            ZStack {
                CrescentMark(part: .dots).fill(dots.opacity(a))
                CrescentMark(part: .disc).fill(disc)
            }
        }
        .accessibilityLabel(live ? "starting" : "stopped")
    }
}

/// The halftone afterimage in the window's bottom-right corner, its centre
/// on the bottom edge. Light appearance draws it smaller and paler, so it
/// never reads as a dark mass on the light page. It shrinks to keep 16 pt
/// clear of the column (every row is in it) and is left out when even
/// its smallest size would touch it.
private struct Accent: View {
    let name: String
    let live: Bool
    let column: Anchor<CGRect>?
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        GeometryReader { geo in
            let dark = scheme == .dark
            let most = 12 * min(1, geo.size.width / 1000) * (dark ? 1 : 0.8)
            let rows = column.map { geo[$0].insetBy(dx: -16, dy: -16) }
            if let unit = Self.unit(most: most, size: geo.size, clear: rows) {
                let color = live ? H.wDisplacerFill : dark ? H.wFill : Color(hex: 0xb0b0b0)
                Afterimage(name: name, rings: 12, unit: unit, centre: Self.centre(unit, geo.size), color: color)
            }
        }
    }

    /// The centre: on the bottom edge, 38 pt in from the right at full size.
    static func centre(_ unit: CGFloat, _ size: CGSize) -> CGPoint {
        CGPoint(x: size.width - 38 * unit / 12, y: size.height)
    }

    /// The largest size from `most` down to 60% of it whose outer ring
    /// (12 rings and the largest dot) stays out of `clear`.
    static func unit(most: CGFloat, size: CGSize, clear: CGRect?) -> CGFloat? {
        guard let clear else { return most }
        var u = most
        while u >= most * 0.6 {
            let c = centre(u, size)
            let dx = max(clear.minX - c.x, 0, c.x - clear.maxX), dy = max(clear.minY - c.y, 0, c.y - clear.maxY)
            if hypot(dx, dy) >= 12.39 * u { return u }
            u -= 0.25
        }
        return nil
    }
}

private struct ColumnBoundsKey: PreferenceKey {
    static let defaultValue: Anchor<CGRect>? = nil
    static func reduce(value: inout Anchor<CGRect>?, nextValue: () -> Anchor<CGRect>?) { value = value ?? nextValue() }
}

private struct UnreachableLeadKey: EnvironmentKey { static let defaultValue: CGFloat = 56 }

extension EnvironmentValues {
    /// How far the rows under a state's head are indented.
    var unreachableLead: CGFloat {
        get { self[UnreachableLeadKey.self] }
        set { self[UnreachableLeadKey.self] = newValue }
    }
}

private struct Actions<C: View>: View {
    @ViewBuilder let content: C
    @Environment(\.unreachableLead) private var lead
    var body: some View {
        HStack(spacing: 8) { content }
            .padding(.top, 22)
            .padding(.leading, lead)
    }
}

private struct Section<C: View>: View {
    let title: String
    var count = ""
    var when = ""
    @ViewBuilder let content: C
    @Environment(\.unreachableLead) private var lead

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(alignment: .firstTextBaseline, spacing: 10) {
                Text(title).fontWeight(.semibold)
                if !count.isEmpty { Text(count).font(.system(size: 12)).foregroundStyle(H.wText2) }
                Spacer()
                if !when.isEmpty {
                    HStack(spacing: 5) { Glyph("clock", size: 12, tint: .text2, surface: UnreachableView.surface); Text(when) }
                        .font(.system(size: 12)).foregroundStyle(H.wText2)
                }
            }
            .frame(height: 24)
            .overlay(alignment: .bottom) { Rule() }
            content
        }
        .padding(.top, 40)
        .padding(.leading, lead)
    }
}

private struct Rule: View {
    var body: some View { H.wSep.frame(height: 1) }
}

private struct Dot: View {
    let text: String
    let color: Color
    let textColor: Color
    var body: some View {
        HStack(spacing: 6) {
            Circle().fill(color).frame(width: 7, height: 7)
            Text(text).foregroundStyle(textColor)
        }
    }
}

/// A macOS push button in the palette's colours (``H``): the default one
/// neutral, light on dark, never Displacer's colour.
struct UButton: View {
    let title: String
    var primary = false
    var kbd: String?
    var disabled = false
    let action: () -> Void

    init(_ title: String, primary: Bool = false, kbd: String? = nil, disabled: Bool = false, action: @escaping () -> Void) {
        self.title = title
        self.primary = primary
        self.kbd = kbd
        self.disabled = disabled
        self.action = action
    }

    var body: some View {
        Button(action: action) {
            HStack(spacing: 7) {
                Text(title).fontWeight(primary ? .medium : .regular)
                if let kbd { Text(kbd).font(.system(size: 11)) }
            }
        }
        .buttonStyle(UButtonStyle(primary: primary))
        .disabled(disabled)
    }
}

private struct UButtonStyle: ButtonStyle {
    let primary: Bool
    @Environment(\.isEnabled) private var enabled

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(.system(size: 13))
            .foregroundStyle(primary && enabled ? H.wPriText : enabled ? H.wText : H.wText2)
            .padding(.horizontal, 14)
            .frame(height: 28)
            .background(RoundedRectangle(cornerRadius: 6).fill(
                primary && enabled ? H.wPri.opacity(configuration.isPressed ? 0.85 : 1)
                    : configuration.isPressed && enabled ? H.wBtnHover : H.wBtn))
            .overlay(RoundedRectangle(cornerRadius: 6).stroke(primary && enabled ? H.wPri : H.wEdge3, lineWidth: 1))
    }
}

private struct SmallButton: View {
    let title: String
    let done: Bool
    let action: () -> Void
    init(_ title: String, done: Bool = false, action: @escaping () -> Void) { self.title = title; self.done = done; self.action = action }

    var body: some View {
        Button(action: action) {
            Text(done ? "Copied" : title).font(.system(size: 12))
                .foregroundStyle(done ? H.wText2 : H.wText)
                .padding(.horizontal, 9).frame(height: 22)
                .background(RoundedRectangle(cornerRadius: 5).fill(H.wBtn))
                .overlay(RoundedRectangle(cornerRadius: 5).stroke(H.wEdge3, lineWidth: 1))
        }
        .buttonStyle(.plain)
    }
}

/// A checkbox row: the box, and its label.
private struct CheckRow: View {
    let on: Bool
    let label: String
    let toggle: () -> Void

    var body: some View {
        Button(action: toggle) {
            HStack(spacing: 7) {
                ZStack {
                    RoundedRectangle(cornerRadius: 4).fill(on ? H.wPri : H.wBtn)
                    RoundedRectangle(cornerRadius: 4).stroke(on ? H.wPri : H.wEdge3, lineWidth: 1)
                    if on {
                        Image(systemName: "checkmark").font(.system(size: 9, weight: .bold)).foregroundStyle(H.wPriText)
                    }
                }
                .frame(width: 14, height: 14)
                Text(label)
            }
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(.isToggle)
        .accessibilityValue(on ? "on" : "off")
    }
}
