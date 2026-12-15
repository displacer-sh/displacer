import Foundation
@preconcurrency import Sparkle

/// Installs a new release of the app when a person asks. The daemon decides
/// what to offer (`GET /app/v1/update`, `release.Suggest`) and names the
/// Sparkle feed. This only installs from it: Sparkle downloads the update,
/// checks its EdDSA signature and the Developer ID, swaps the app and
/// relaunches it. Sparkle never checks on its own and never shows its own
/// windows. Its steps arrive at ``UpdateDriver`` and show in the app's UI.
@MainActor @Observable
final class AppUpdater {
    enum Phase: String {
        case idle, checking, downloading, extracting, ready, installing, failed
    }

    /// Where the install is.
    private(set) var phase = Phase.idle
    /// 0 to 1 while downloading or extracting.
    private(set) var progress = 0.0
    /// Why it failed, when it did.
    private(set) var error: String?

    /// Called on every change, for the window's page.
    @ObservationIgnored var onChange: (() -> Void)?

    @ObservationIgnored private var feed: String?
    @ObservationIgnored private var updater: SPUUpdater?
    @ObservationIgnored private var driver: UpdateDriver?
    @ObservationIgnored private var delegate: FeedDelegate?
    @ObservationIgnored private var readyReply: ((SPUUserUpdateChoice) -> Void)?
    @ObservationIgnored private var expected: UInt64 = 0
    @ObservationIgnored private var received: UInt64 = 0

    /// The version the app shows: plain X.Y.Z.
    static var version: String {
        Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "0.0.0"
    }

    /// The full version the app was built as (0.4.1-dev.3+gabc1234 for a
    /// dev build), which the daemon weighs: a dev build is offered nothing.
    static var build: String {
        Bundle.main.object(forInfoDictionaryKey: "DisplacerVersion") as? String ?? version
    }

    /// Whether this build can install updates at all: it carries Sparkle's
    /// public key, which only a release build does.
    static var canInstall: Bool {
        !(Bundle.main.object(forInfoDictionaryKey: "SUPublicEDKey") as? String ?? "").isEmpty
    }

    private static let restartKey = "DaemonRestartAfterUpdateFrom"

    /// The build the app updated from, once, if the app was just updated
    /// and hasn't restarted the daemon yet. A daemon still on that build
    /// is the old app's own, so the new app restarts it on its own binary.
    /// Services keep running: a daemon's restart leaves its containers be.
    static func takeDaemonRestart() -> String? {
        let d = UserDefaults.standard
        guard let from = d.string(forKey: restartKey) else { return nil }
        guard from != build else { return nil } // the update hasn't happened yet
        d.removeObject(forKey: restartKey)
        return from
    }

    /// What the page and the panel read.
    var state: [String: Any] {
        var s: [String: Any] = ["phase": phase.rawValue, "progress": progress]
        if let error { s["error"] = error }
        return s
    }

    /// Downloads and prepares the newest release in the feed. When it's
    /// ready, ``restart()`` installs it.
    func install(feed: String) {
        guard Self.canInstall else { return fail("This build can't install updates.") }
        guard phase == .idle || phase == .failed else { return }
        self.feed = feed
        error = nil
        if updater == nil {
            let driver = UpdateDriver(owner: self)
            let delegate = FeedDelegate(owner: self)
            let u = SPUUpdater(hostBundle: .main, applicationBundle: .main, userDriver: driver, delegate: delegate)
            u.automaticallyChecksForUpdates = false
            u.automaticallyDownloadsUpdates = false
            do { try u.start() } catch { return fail(error.localizedDescription) }
            (self.driver, self.delegate, updater) = (driver, delegate, u)
        }
        set(.checking)
        updater?.checkForUpdates()
    }

    /// Quits and installs the downloaded update; the app comes back on its own.
    /// The daemon keeps running the old build through the restart, so the
    /// new app restarts it once it's back (``takeDaemonRestart()``).
    func restart() {
        guard phase == .ready, let reply = readyReply else { return }
        readyReply = nil
        UserDefaults.standard.set(Self.build, forKey: Self.restartKey)
        set(.installing)
        reply(.install)
    }

    fileprivate var feedURL: String? { feed }

    // What UpdateDriver reports, step by step.

    func set(_ p: Phase, progress: Double = 0) {
        phase = p
        self.progress = progress
        onChange?()
    }

    func fail(_ message: String) {
        error = message
        readyReply = nil
        set(.failed)
    }

    func ready(_ reply: @escaping (SPUUserUpdateChoice) -> Void) {
        readyReply = reply
        set(.ready, progress: 1)
    }

    func downloadStarted() { expected = 0; received = 0; set(.downloading) }
    func expect(_ n: UInt64) { expected = n }
    func receive(_ n: UInt64) {
        received += n
        set(.downloading, progress: expected > 0 ? min(1, Double(received) / Double(expected)) : 0)
    }

    func done() {
        guard phase != .failed else { return }
        readyReply = nil
        set(.idle)
    }
}

/// Hands Sparkle the feed the daemon named.
private final class FeedDelegate: NSObject, SPUUpdaterDelegate, @unchecked Sendable {
    private weak var owner: AppUpdater?
    init(owner: AppUpdater) { self.owner = owner }

    func feedURLString(for updater: SPUUpdater) -> String? {
        MainActor.assumeIsolated { owner?.feedURL }
    }
}
