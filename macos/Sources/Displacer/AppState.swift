import Foundation

/// GET /app/v1/attention, one entry (internal/daemon.Problem): something
/// that needs a look, as the daemon judges it. The panel shows these
/// entries and the live state as they are, and the window's page reads the
/// same routes, so the two can't disagree.
struct Attention: Decodable, Equatable {
    /// "docker", "machine" or "instance".
    let kind: String
    /// The machine, or the instance's project.
    let subject: String
    /// The instance's ID and, for a worktree, its branch.
    let instance: String?
    let branch: String?
    /// The short line: "unreachable", "api exited 1", "db, cache down".
    let what: String
    let why: String?
    let fix: String?
    /// How many services of their own a down machine runs.
    let services: Int?
    /// An instance's stopped services.
    let down: [String]?
    let since: String?
}

/// GET /app/v1/live (internal/daemon.Live): the overall state and the work
/// in progress.
struct LiveState: Decodable, Equatable {
    /// One piece of work in progress on an instance.
    struct Work: Decodable, Equatable {
        let instance: String
        /// starting, stopping, or a service's work (moving, building, …).
        let doing: String
        let service: String?
        /// The coding agent attached to the instance, by its client's name.
        let agent: String?
    }

    /// "idle", "live" or "problem".
    let state: String
    let work: [Work]
    let problems: Int
    let hubDown: Bool?
    let asOf: String?
}

/// One line of GET /app/v1/stream (internal/daemon.StreamMessage), the
/// fields the panel acts on. The window's page gets the line as it came.
struct StreamMessage: Decodable {
    /// "event", "snapshot", "stats" or "ping".
    let type: String
    let event: DaemonEvent?
    /// The instances whose status changed, on a snapshot.
    let changed: [String]?
}
