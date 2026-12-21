import Foundation
import Observation

/// GET /app/v1/update's answer, as much as the panel reads: what the
/// release channel offers this app (internal/daemon.AppUpdate).
struct AppOffer: Decodable, Equatable {
    let kind: String?
    let version: String?
    /// A new minor or major, which the app suggests; a patch it only marks.
    var suggested: Bool { kind == "minor" || kind == "major" }
}

/// GET /v1/info (internal/daemon.Info).
struct DaemonInfo: Decodable, Equatable {
    struct Agent: Decodable, Equatable, Identifiable {
        let name: String
        let addr: String
        let connected: Bool
        /// Not up yet, but only just added (the daemon started): not down.
        let connecting: Bool?
        let path: String?
        let via: String?
        /// While it is down: why, and what fixes it (internal/daemon/why.go).
        let why: String?
        let fix: String?
        var id: String { name }
        var isConnecting: Bool { !connected && (connecting ?? false) }
    }

    struct Project: Decodable, Equatable, Identifiable {
        /// The instance ID.
        let name: String
        let project: String
        let instance: String
        let branch: String?
        let dir: String
        let state: String
        let remote: String?
        /// Waiting or failed: what for, or why.
        let why: String?
        var id: String { name }
    }

    /// A coding agent connected to the MCP server (internal/daemon.CodingAgent).
    struct CodingAgent: Decodable, Equatable, Identifiable {
        let id: Int
        let client: String
        let title: String?
        let dir: String
        /// The running instance whose directory holds dir, if any.
        let instance: String?
        /// What its last call through displacer says it is at ("editing api"), if anything.
        let doing: String?
    }

    let node: String
    let pid: Int
    /// The daemon's build; nil from a daemon that doesn't say.
    let version: String?
    let agents: [Agent]
    let projects: [Project]
    let codingAgents: [CodingAgent]?

    /// The team's machines, without the hub (an agent named "NAME (hub)").
    var machines: [Agent] { agents.filter { !$0.isHub } }
    var hub: Agent? { agents.first { $0.isHub } }
}

extension DaemonInfo.Agent {
    var isHub: Bool { name.hasSuffix(" (hub)") }
    /// Down, not just connecting.
    var isDown: Bool { !connected && !isConnecting }
}

/// GET /v1/events, one line (internal/controller.Event).
struct DaemonEvent: Decodable, Identifiable {
    let time: String
    let project: String?
    let message: String
    /// Set on an instance's lifecycle events: starting, up, stopping, down,
    /// waiting or failed.
    let state: String?
    let id = UUID()

    private enum CodingKeys: String, CodingKey { case time, project, message, state }
}

/// GET /v1/stats?last=1 (internal/daemon.Stats), the fields the menu shows.
struct DaemonStats: Decodable {
    struct Machine: Decodable {
        struct Sample: Decodable, Equatable {
            let cpus: Int?
            let cpuPercent: Double
            let memUsed: UInt64
            let memTotal: UInt64
            let containers: Int?
        }
        let name: String
        let samples: [Sample]
        let error: String?
    }
    let machines: [Machine]
}

/// GET /v1/projects/{id} (internal/controller.Status), reduced to what the
/// menu shows for an instance.
struct InstanceSummary: Decodable, Equatable {
    /// Running services, counting one-shot jobs that finished.
    let up: Int
    /// Services the worktree forked from its base.
    let forks: Int
    /// What `displacer sync` would fork or redeploy.
    let suggestions: Int

    /// The team's base this instance runs on (status "team"), if any.
    let team: TeamBase?
    /// The person chose their own base over the team's (`team own`).
    let ownBase: Bool
    /// Services on a team's shared server (can go to a server of one's
    /// own), and those the person took off it (can go back).
    let shared: [String]
    let own: [String]
    /// Services `displacer offline` brought to this Mac that haven't gone back.
    let away: Int

    struct TeamBase: Decodable, Equatable {
        let team: String
        let node: String
        let repo: String?
        let sha: String?
    }

    private struct Service: Decodable {
        let service: String
        let state: String
        let forked: Bool?
        let shared: String?
        let own: Bool?
        /// The team whose base runs the service, which isn't the person's
        /// to move.
        let team: String?
        /// The server the service came home from.
        let away: String?
    }
    private struct Suggestions: Decodable {
        let fork: [String: String]?
        let redeploy: [String: String]?
    }
    private enum CodingKeys: String, CodingKey { case services, suggestions, team, ownBase }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        let services = try c.decodeIfPresent([Service].self, forKey: .services) ?? []
        up = services.filter { $0.state == "running" || $0.state == "done" }.count
        forks = services.filter { $0.forked == true }.count
        let s = try c.decodeIfPresent(Suggestions.self, forKey: .suggestions)
        suggestions = (s?.fork?.count ?? 0) + (s?.redeploy?.count ?? 0)
        team = try c.decodeIfPresent(TeamBase.self, forKey: .team)
        ownBase = try c.decodeIfPresent(Bool.self, forKey: .ownBase) ?? false
        shared = services.filter { !($0.shared ?? "").isEmpty && ($0.team ?? "").isEmpty }.map(\.service)
        own = services.filter { $0.own == true }.map(\.service)
        away = services.filter { !($0.away ?? "").isEmpty }.count
    }
}

/// GET /v1/team (internal/device.Summary), the fields the panel shows.
struct TeamSummary: Decodable, Equatable {
    let name: String?
    let person: String?
    let identity: String?
    let people: Int?
    /// The daemon's judgment that this Mac works solo (TeamView.Personal).
    /// An older daemon doesn't say, and then one person is solo.
    let solo: Bool?

    enum CodingKeys: String, CodingKey {
        case name, person, identity, people
        case solo = "personal"
    }

    /// Working solo: the panel's header names the person, not a team.
    var personal: Bool { solo ?? ((people ?? 0) <= 1) }
    var title: String {
        if personal, let who = [identity, person].compactMap({ $0 }).first(where: { !$0.isEmpty }) {
            return who.split(separator: "@").first.map(String.init) ?? who
        }
        return name.flatMap { $0.isEmpty ? nil : $0 } ?? "displacer"
    }
}

/// GET /v1/prefs (daemon/prefs.go): the projects the person pinned, in
/// their order, and when they last looked at what happened, shared with
/// the UI's Activity. A daemon without it answers 404; then nothing is
/// pinned and the app counts on its own.
struct Prefs: Decodable, Equatable {
    let pinned: [String]?
    let lastLooked: String?
}

/// What the app last saw of the daemon, kept after it goes away, so the
/// Unreachable screen and the panel can say what was running and when.
struct Snapshot: Equatable {
    let info: DaemonInfo
    let at: Date
    var machines: [String: DaemonStats.Machine.Sample]
    var summaries: [String: InstanceSummary]
    var team: TeamSummary?
}

/// The daemon as the menu sees it: whether it's running and what it holds.
/// It holds the daemon's stream open (``follow()``) and re-reads what
/// each message says changed, so it changes as the daemon does; with no
/// daemon it checks for one every two seconds. The window's page gets the
/// same stream through it, so the app holds one stream for both.
@MainActor @Observable
final class DaemonModel {
    private(set) var info: DaemonInfo?
    private(set) var events: [DaemonEvent] = []
    private(set) var lastError: String?
    /// "Starting…" or "Stopping…" while a start or stop runs.
    private(set) var busy: String?
    /// Each machine's latest sample, by node name; empty for a daemon that
    /// predates /v1/stats.
    private(set) var machines: [String: DaemonStats.Machine.Sample] = [:]
    /// Each instance's counts and sync suggestions, by instance ID. Read
    /// for every instance when the menu opens, and for an instance when the
    /// stream says its status changed.
    private(set) var summaries: [String: InstanceSummary] = [:]
    /// What needs a look (/app/v1/attention) and what is in progress
    /// (/app/v1/live), as the daemon judges them: read with the info and
    /// when the stream says a status changed. nil from a daemon without them.
    private(set) var attention: [Attention]?
    private(set) var liveState: LiveState?
    /// Instances with a sync running.
    private(set) var syncing: Set<String> = []
    /// The team this laptop is in (/v1/team), read when the daemon changes.
    private(set) var team: TeamSummary?
    /// The pinned projects (/v1/prefs); nil from a daemon without prefs.
    private(set) var pinned: [String]?
    /// Each machine's latest stats error, by node name: for this Mac, that
    /// Docker can't be reached.
    private(set) var statsErrors: [String: String] = [:]
    /// The last /v1/info and its figures, kept when the daemon goes away.
    private(set) var snapshot: Snapshot?
    /// When the daemon was last seen gone (after being seen running).
    private(set) var goneAt: Date?
    /// When a start began, and when each of its steps was seen done.
    private(set) var startedAt: Date?
    private(set) var startSteps: [String: Date] = [:]
    /// The daemon was asked to stop (by this app), so its going is no crash.
    private(set) var stopRequested = false
    /// Lifecycle events since the person last looked (the panel closed, or
    /// Activity opened in the UI): the status item's count and "Since
    /// you looked".
    private(set) var unseen = 0
    /// When the person last looked, as the daemon's prefs keep it.
    @ObservationIgnored private var lastLooked: Date?

    /// Whether the menu panel is showing. While it is, the figures refresh
    /// when the stream says there are new ones. A daemon without the stream
    /// sends no such word, so then they refresh every two seconds. Closing
    /// the panel counts as looking: what came before is seen, here and in
    /// the UI's Activity.
    var panelOpen = false {
        didSet {
            guard panelOpen != oldValue else { return }
            panelLoop?.cancel()
            panelLoop = nil
            if !panelOpen {
                unseen = 0
                lastLooked = Date()
                Task { await self.markLooked() }
            }
            if panelOpen {
                Task {
                    await self.refreshPrefs()
                    await self.refreshStats()
                    await self.refreshSummaries()
                }
                panelLoop = Task { [weak self] in
                    var tick = 0
                    while !Task.isCancelled {
                        try? await Task.sleep(for: .seconds(2))
                        tick += 1
                        guard self?.streaming == false else { continue }
                        await self?.refreshStats()
                        if tick % 3 == 0 { await self?.refreshSummaries() }
                    }
                }
            }
        }
    }
    @ObservationIgnored private var panelLoop: Task<Void, Never>?

    /// Whether the daemon answered the last read of its info.
    var running: Bool { info != nil }
    /// Whether some machine is down, not just connecting.
    var degraded: Bool { info?.agents.contains { !$0.connected && !$0.isConnecting } ?? false }

    /// Instances grouped by compose project, base first (the daemon's order).
    var projectGroups: [(project: String, instances: [DaemonInfo.Project])] {
        var order: [String] = []
        var groups: [String: [DaemonInfo.Project]] = [:]
        for p in info?.projects ?? [] {
            if groups[p.project] == nil { order.append(p.project) }
            groups[p.project, default: []].append(p)
        }
        return order.map { ($0, groups[$0]!) }
    }

    /// The daemon's control socket.
    @ObservationIgnored let api = UnixHTTP(socketPath: Locator.socketPath)
    @ObservationIgnored private var loop: Task<Void, Never>?
    /// The stream is connected: its notices stand in for the panel's timers.
    @ObservationIgnored var streaming = false
    /// Who else gets each line of the stream (the window's page), by the
    /// ID `listen` gave them.
    @ObservationIgnored var listeners: [UUID: @MainActor (Data) -> Void] = [:]
    @ObservationIgnored private var refreshPending = false
    /// Instances whose events arrived since the last re-read; "" for
    /// daemon-wide ones.
    @ObservationIgnored private var touched: Set<String> = []

    /// Starts watching the daemon: its info, then its stream while it runs,
    /// and a check every two seconds while it doesn't.
    func start() {
        guard loop == nil else { return }
        loop = Task { [weak self] in await self?.watch() }
    }

    /// Reads the info, follows the daemon until it goes (``follow()``
    /// returns when the stream ends), and checks again.
    private func watch() async {
        while !Task.isCancelled {
            await refresh()
            if info != nil {
                await follow()
                await refresh()
            }
            try? await Task.sleep(for: .seconds(2))
        }
    }

    /// What the release channel offers this app, for the panel's row.
    private(set) var appOffer: AppOffer?
    @ObservationIgnored private var offerAt: Date?

    /// Re-reads the offer at most hourly: the daemon reads its channel
    /// less often than that.
    private func refreshOffer() async {
        if let at = offerAt, Date().timeIntervalSince(at) < 3600 { return }
        offerAt = Date()
        let api = self.api
        let q = "/app/v1/update?app=" + (AppUpdater.build.addingPercentEncoding(withAllowedCharacters: .alphanumerics) ?? "")
        if case .success(let o) = await Task.detached(operation: { Result { try api.json(AppOffer.self, "GET", q) } }).value {
            if appOffer != o { appOffer = o }
        }
    }

    /// Re-reads /v1/info now.
    func refresh() async {
        let api = self.api
        let result = await Task.detached { Result { try api.json(DaemonInfo.self, "GET", "/v1/info") } }.value
        switch result {
        case .success(let i):
            let changed = info?.pid != i.pid
            if info != i { info = i }
            goneAt = nil
            lastError = nil
            if stopRequested && busy == nil { stopRequested = false }
            if snapshot?.info != i || changed {
                snapshot = Snapshot(info: i, at: Date(), machines: machines, summaries: summaries, team: team)
            }
            if changed {
                await refreshTeam()
                await refreshPrefs()
            }
            noteStartSteps()
            if let from = AppUpdater.takeDaemonRestart(), i.version == from { restartDaemon() }
            await refreshOffer()
            await refreshJudgments()
        case .failure:
            if info != nil { goneAt = Date() }
            info = nil
            machines = [:]
            summaries = [:]
            statsErrors = [:]
            attention = nil
            liveState = nil
        }
    }

    /// Re-reads what needs a look and what is in progress. A daemon without
    /// the routes answers 404, and then there are none; any other failure
    /// keeps what was read last.
    func refreshJudgments() async {
        guard info != nil else { return }
        let api = self.api
        async let a = Task.detached { Result { try api.json([Attention].self, "GET", "/app/v1/attention") } }.value
        async let l = Task.detached { Result { try api.json(LiveState.self, "GET", "/app/v1/live") } }.value
        let (ra, rl) = await (a, l)
        let na = Self.answer(ra, else: attention), nl = Self.answer(rl, else: liveState)
        if na != attention { attention = na }
        if nl != liveState { liveState = nl }
    }

    /// What a read gives: its value, nil for a 404 (the daemon has no such
    /// route), or old for any other failure.
    private static func answer<T>(_ r: Result<T, Error>, else old: T?) -> T? {
        switch r {
        case .success(let v): return v
        case .failure(UnixHTTP.Failure.status(404, _)): return nil
        case .failure: return old
        }
    }

    /// Re-reads the team this laptop is in.
    func refreshTeam() async {
        let api = self.api
        let t = await Task.detached { try? api.json(TeamSummary.self, "GET", "/v1/team") }.value
        if t != team { team = t }
        snapshot?.team = t
    }

    /// Re-reads the pinned projects and when the person last looked. A look
    /// in the UI's Activity since the app's own restarts the unseen count
    /// from then.
    func refreshPrefs() async {
        let api = self.api
        let p = await Task.detached { try? api.json(Prefs.self, "GET", "/v1/prefs") }.value
        let next = p.map { $0.pinned ?? [] }
        if next != pinned { pinned = next }
        if let at = p?.lastLooked.flatMap(Self.date), lastLooked.map({ at > $0 }) ?? true {
            lastLooked = at
            let n = events.filter { e in e.state != nil && (Self.date(e.time).map { $0 > at } ?? false) }.count
            if !panelOpen, n != unseen { unseen = n }
        }
    }

    /// Tells the daemon the person looked now (POST /v1/prefs {"looked":true}).
    private func markLooked() async {
        let api = self.api
        _ = await Task.detached { try? api.request("POST", "/v1/prefs", body: Data(#"{"looked":true}"#.utf8)) }.value
    }

    /// An RFC 3339 time, with or without fractions of a second.
    static func date(_ s: String) -> Date? {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        if let d = f.date(from: s) { return d }
        f.formatOptions = [.withInternetDateTime]
        return f.date(from: s)
    }

    /// While a start runs, notes when each step the Unreachable screen
    /// shows was first seen done. The daemon pings Docker before it serves
    /// its socket, so an answer means both are done.
    private func noteStartSteps() {
        guard startedAt != nil, let i = info else { return }
        let now = Date()
        func done(_ k: String) { if startSteps[k] == nil { startSteps[k] = now } }
        done("docker")
        done("socket")
        if !i.projects.contains(where: { $0.state == "starting" || $0.state == "waiting" }) { done("projects") }
        if !i.agents.contains(where: { $0.isConnecting }) { done("links") }
        finishStart()
    }

    /// Whether the window's page has loaded. It's bundled with the app, so
    /// it's usually loaded long before a start, and a start doesn't load it
    /// again: the "web" step counts it as done whenever it's loaded.
    private(set) var pageLoaded = false

    /// The window's page loaded, or began loading again (`loaded` false).
    func setPageLoaded(_ loaded: Bool) {
        pageLoaded = loaded
        finishStart()
    }

    /// Marks the window's step done once its page is loaded, and ends the
    /// start when every step is done.
    func finishStart() {
        guard startedAt != nil, pageLoaded else { return }
        if startSteps["web"] == nil { startSteps["web"] = Date() }
        if ["projects", "links"].allSatisfy({ startSteps[$0] != nil }) {
            startedAt = nil
            startSteps = [:]
        }
    }

    /// Re-reads each machine's latest CPU and memory.
    func refreshStats() async {
        guard info != nil else { return }
        let api = self.api
        let r = await Task.detached { try? api.json(DaemonStats.self, "GET", "/v1/stats?last=1") }.value
        var m: [String: DaemonStats.Machine.Sample] = [:]
        var errs: [String: String] = [:]
        for machine in r?.machines ?? [] {
            if let s = machine.samples.last { m[machine.name] = s }
            if let e = machine.error, !e.isEmpty { errs[machine.name] = e }
        }
        if machines != m { machines = m }
        if statsErrors != errs { statsErrors = errs }
        if !m.isEmpty { snapshot?.machines = m }
    }

    /// Docker on this Mac can't be reached: its stats say so.
    var dockerError: String? {
        guard let node = info?.node, let e = statsErrors[node] else { return nil }
        let l = e.lowercased()
        return l.contains("docker") || l.contains("cannot connect") ? e : nil
    }

    /// Re-reads every instance's status, all at once, or only those in
    /// `only`; an instance that is gone loses its summary.
    func refreshSummaries(only: Set<String>? = nil) async {
        guard let all = info?.projects.filter({ $0.state == "up" }).map(\.name) else { return }
        let ids = only.map { o in all.filter { o.contains($0) } } ?? all
        let api = self.api
        let got = await withTaskGroup(of: (String, InstanceSummary?).self) { group in
            for id in ids {
                let path = "/v1/projects/" + (id.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? id)
                group.addTask { (id, try? api.json(InstanceSummary.self, "GET", path)) }
            }
            var out: [String: InstanceSummary] = [:]
            for await (id, s) in group { if let s { out[id] = s } }
            return out
        }
        var next = only == nil ? [:] : summaries.filter { all.contains($0.key) }
        for (id, sum) in got { next[id] = sum }
        if only != nil {
            for id in ids where got[id] == nil { next[id] = nil }
        }
        if next != summaries { summaries = next }
        if !next.isEmpty { snapshot?.summaries = next }
    }

    /// Adds the project at a compose file (as `displacer up -f FILE` does) and
    /// answers its instance ID.
    func addProject(file: String) async throws -> String {
        struct Status: Decodable { let id: String?; let project: String? }
        let api = self.api
        let body = try JSONEncoder().encode(["file": file])
        let st = try await Task.detached { try api.json(Status.self, "POST", "/v1/projects", body: body, timeout: 900) }.value
        await refresh()
        return st.id ?? st.project ?? ""
    }

    /// Runs `sync` on an overlay: forks and redeploys what it suggests.
    func sync(_ id: String) {
        guard !syncing.contains(id) else { return }
        syncing.insert(id)
        lastError = nil
        let api = self.api
        let path = "/v1/projects/" + (id.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? id) + "/sync"
        Task {
            let r = await Task.detached { Result { try api.request("POST", path, timeout: 900) } }.value
            switch r {
            case .success(let resp) where resp.status != 200:
                let msg = (try? JSONDecoder().decode([String: String].self, from: resp.body))?["error"]
                lastError = "sync \(id): " + (msg ?? "failed (\(resp.status))")
            case .failure(let e):
                lastError = "sync \(id): " + e.localizedDescription
            default:
                break
            }
            syncing.remove(id)
            await refreshSummaries()
        }
    }

    /// Coalesces the bursts of events a move or start produces into one
    /// re-read of the info and of the instances they were about. A
    /// lifecycle event (a project starting, up, stopping, down) is re-read
    /// at once, so the menu shows the step rather than skipping it. With the
    /// stream, the instances are re-read when the snapshot's notice names
    /// them instead.
    private func refreshSoon(now: Bool = false) {
        guard !refreshPending else { return }
        refreshPending = true
        Task {
            if !now { try? await Task.sleep(for: .milliseconds(250)) }
            refreshPending = false
            let ids = touched
            touched = []
            await refresh()
            if streaming {
                return
            } else if panelOpen {
                await refreshSummaries()
            } else {
                await refreshSummaries(only: ids)
            }
        }
    }

    /// Streams /v1/events until the daemon goes away: for a daemon without
    /// /app/v1/stream.
    func followEvents() async {
        let path = api.socketPath
        guard let conn = try? UnixHTTP.Connection(path: path, timeout: nil) else { return }
        await withTaskCancellationHandler {
            await Task.detached { [weak self] in
                try? UnixHTTP(socketPath: path).stream("/v1/events", conn: conn) { line in
                    guard let e = try? JSONDecoder().decode(DaemonEvent.self, from: line) else { return true }
                    Task { @MainActor in self?.received(e) }
                    return true
                }
                conn.close()
            }.value
        } onCancel: {
            conn.close()
        }
    }

    /// Acts on one event: keeps the last five, counts a lifecycle event as
    /// unseen while the panel is closed, and re-reads what it touched. An
    /// unseen event also re-reads the prefs, in case the person looked in
    /// the UI's Activity meanwhile.
    func received(_ e: DaemonEvent) {
        events.append(e)
        if events.count > 5 { events.removeFirst(events.count - 5) }
        if e.state != nil && !panelOpen {
            unseen += 1
            Task { await self.refreshPrefs() }
        }
        touched.insert(e.project ?? "")
        refreshSoon(now: e.state != nil)
    }

    /// Starts the daemon (`displacer daemon start`), or spawns it for a
    /// binary that predates that command.
    func startDaemon() {
        guard busy == nil else { return }
        startedAt = Date()
        startSteps = [:]
        run("Starting…", ["daemon", "start"], fallback: Self.spawnDaemon)
    }

    /// Stops the daemon (`displacer daemon stop`).
    func stopDaemon() {
        stopRequested = true
        run("Stopping…", ["daemon", "stop"])
    }

    /// Stops the daemon and starts it again, on the binary the app runs
    /// now (after an update).
    func restartDaemon() {
        guard busy == nil else { return }
        stopRequested = true
        busy = "Restarting…"
        lastError = nil
        Task {
            do { _ = try await CLI.run(["daemon", "stop"]) } catch { lastError = error.localizedDescription }
            busy = nil
            await refresh()
            startDaemon()
        }
    }

    /// The start is over (it failed, or the daemon is up and the window
    /// isn't showing it): forget its steps.
    func endStart() {
        startedAt = nil
        startSteps = [:]
    }

    /// Runs a base on the team's base or the person's own
    /// (`displacer team own|share`).
    func setOwnBase(_ id: String, own: Bool) {
        run(own ? "Starting your own base…" : "Joining the team's base…",
            ["team", own ? "own" : "share", "--project", id], refresh: id)
    }

    /// Moves a team-shared service to a server of the person's own, or back
    /// to the team's (`displacer team own|share SERVICE`).
    func setOwnServer(_ id: String, service: String, own: Bool) {
        run(own ? "\(service): your own server…" : "\(service): back to the team's…",
            ["team", own ? "own" : "share", service, "--project", id], refresh: id)
    }

    /// Runs a CLI command with `label` showing as busy, then re-reads the
    /// info and the summaries it touched. When the binary doesn't know the
    /// command, `fallback` runs instead and the info is polled every 200 ms,
    /// up to ten seconds, until the daemon answers.
    private func run(_ label: String, _ args: [String], refresh id: String? = nil, fallback: (() throws -> Void)? = nil) {
        guard busy == nil else { return }
        busy = label
        lastError = nil
        Task {
            do {
                _ = try await CLI.run(args)
            } catch let e as CLI.Failure where e.message.contains("unknown command") && fallback != nil {
                do { try fallback?() } catch { lastError = error.localizedDescription }
                for _ in 0..<50 where info == nil {
                    try? await Task.sleep(for: .milliseconds(200))
                    await refresh()
                }
            } catch {
                lastError = error.localizedDescription
            }
            busy = nil
            await refresh()
            if info == nil { endStart() }
            if let id {
                await refreshSummaries(only: [id])
            } else if args.contains("--all") {
                await refreshSummaries()
            }
        }
    }

    /// Starts `displacer daemon` in the background, logging to daemon.log,
    /// for a displacer older than `daemon start`.
    private static func spawnDaemon() throws {
        guard let bin = Locator.binary else { throw CLI.Failure(message: "displacer not found") }
        try FileManager.default.createDirectory(at: Locator.configDir, withIntermediateDirectories: true)
        let logPath = Locator.daemonLog.path
        if !FileManager.default.fileExists(atPath: logPath) {
            FileManager.default.createFile(atPath: logPath, contents: nil, attributes: [.posixPermissions: 0o600])
        }
        let log = try FileHandle(forWritingTo: Locator.daemonLog)
        log.seekToEndOfFile()
        let p = Process()
        p.executableURL = bin
        p.arguments = ["daemon"]
        p.environment = Locator.childEnvironment
        p.standardOutput = log
        p.standardError = log
        p.standardInput = FileHandle.nullDevice
        try p.run()
    }
}

#if DEBUG
/// A made-up state for the shot harness (``Shots``).
struct ModelFixture {
    var info: DaemonInfo?
    var machines: [String: DaemonStats.Machine.Sample] = [:]
    var summaries: [String: InstanceSummary] = [:]
    var team: TeamSummary?
    var pinned: [String]?
    var events: [DaemonEvent] = []
    var unseen = 0
    var snapshot: Snapshot?
    var goneAt: Date?
    var startedAt: Date?
    var startSteps: [String: Date] = [:]
    var statsErrors: [String: String] = [:]
    var lastError: String?
    var syncing: Set<String> = []
    var stopRequested = false
    var attention: [Attention]?
    var liveState: LiveState?
}

extension DaemonModel {
    /// Replaces the model's state with a fixture's.
    func load(_ f: ModelFixture) {
        info = f.info; machines = f.machines; summaries = f.summaries; team = f.team; pinned = f.pinned
        events = f.events; unseen = f.unseen; snapshot = f.snapshot; goneAt = f.goneAt; startedAt = f.startedAt
        startSteps = f.startSteps; statsErrors = f.statsErrors; lastError = f.lastError; syncing = f.syncing
        stopRequested = f.stopRequested; attention = f.attention; liveState = f.liveState
    }
}
#endif
