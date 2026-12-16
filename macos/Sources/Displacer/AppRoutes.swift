import Foundation

/// What the window's page may reach through `displacer://app/`: the API
/// routes it may carry to the daemon's socket, and the files of the UI it
/// is served from. Both are pure, so they can be tested without a web view.
enum AppRoutes {
    /// The API routes the page may call, as method and path pattern; `*` is
    /// one path segment. Anything else answers 404 without reaching the
    /// socket, so a bug or injected markup in the page can't reach shutdown,
    /// the coding routes or anything else the UI doesn't use. Events are not
    /// here: the app pushes them (AppEvents).
    static let allowed: [(method: String, pattern: String)] = [
        ("GET", "/v1/info"),
        ("GET", "/v1/stats"),
        ("GET", "/v1/prefs"),
        ("GET", "/v1/machines"),
        ("GET", "/v1/team"),
        ("GET", "/v1/events/recent"),
        ("GET", "/v1/projects/*"),
        ("GET", "/v1/projects/*/logs"),
        ("GET", "/v1/projects/*/home"),
        ("GET", "/app/v1/live"),
        ("GET", "/app/v1/attention"),
        ("GET", "/app/v1/statuses"),
        ("GET", "/app/v1/update"),
        ("GET", "/app/v1/map/*"),
        ("GET", "/app/v1/projects"),
        ("GET", "/app/v1/marks"),
        ("GET", "/v1/events/history"),
        ("GET", "/v1/coding/calls"),
        ("POST", "/v1/prefs"),
        ("POST", "/v1/home"),
        ("POST", "/v1/projects/*/place"),
        ("POST", "/v1/projects/*/fork"),
        ("POST", "/v1/projects/*/unfork"),
        ("POST", "/v1/projects/*/sync"),
        ("POST", "/v1/projects/*/base"),
        ("GET", "/app/v1/settings"),
        ("PUT", "/app/v1/settings"),
        ("GET", "/v1/projects/*/agents"),
        ("POST", "/v1/projects/*/agents"),
        ("POST", "/v1/team/join"),
        ("POST", "/v1/team/leave"),
        ("POST", "/v1/team/move"),
        ("POST", "/v1/machines/rm"),
        ("POST", "/v1/machines/offer"),
        ("POST", "/v1/machines/confirm"),
        ("POST", "/v1/machines/cancel"),
        ("POST", "/v1/machines/*/drain"),
        ("POST", "/v1/machines/*/update"),
    ]

    /// Whether a path is an API request at all (allowed or not), rather
    /// than one of the UI's files.
    static func isAPI(_ path: String) -> Bool {
        path.hasPrefix("/v1/") || path.hasPrefix("/app/v1/")
    }

    /// Whether the page may send `method` to `path`. The path is the URL's
    /// percent-encoded path, without its query. A path with `..`, an empty
    /// segment or an encoded slash is refused outright, so no spelling of a
    /// path can match a pattern and mean another route.
    static func allows(_ method: String, _ path: String) -> Bool {
        let lower = path.lowercased()
        guard !path.contains(".."), !path.contains("//"), !lower.contains("%2f"), !lower.contains("%5c") else { return false }
        let segs = path.split(separator: "/", omittingEmptySubsequences: false).dropFirst()
        return allowed.contains { route in
            guard route.method == method.uppercased() else { return false }
            let want = route.pattern.split(separator: "/", omittingEmptySubsequences: false).dropFirst()
            guard want.count == segs.count else { return false }
            return zip(want, segs).allSatisfy { w, s in w == "*" ? !s.isEmpty : w == s }
        }
    }

    /// The file under `root` that answers `path` (the URL's decoded path):
    /// the file itself when `isFile` says it is one, else `index.html`, so
    /// the page's own routes load the app. Nil for a path that would leave
    /// `root`.
    static func asset(_ path: String, in root: URL, isFile: (URL) -> Bool) -> URL? {
        let base = root.standardizedFileURL
        let index = base.appendingPathComponent("index.html")
        let rel = path.split(separator: "/").map(String.init)
        if rel.contains(where: { $0 == ".." || $0.contains("\0") || $0.contains("\\") }) { return nil }
        if rel.isEmpty { return index }
        let file = rel.reduce(base) { $0.appendingPathComponent($1) }.standardizedFileURL
        guard file.path.hasPrefix(base.path.hasSuffix("/") ? base.path : base.path + "/") else { return nil }
        return isFile(file) ? file : index
    }

    /// The Content-Type for a UI file, by its extension.
    static func contentType(_ file: URL) -> String {
        switch file.pathExtension.lowercased() {
        case "html": return "text/html; charset=utf-8"
        case "js", "mjs": return "text/javascript; charset=utf-8"
        case "css": return "text/css; charset=utf-8"
        case "svg": return "image/svg+xml"
        case "png": return "image/png"
        case "woff2": return "font/woff2"
        case "json", "map": return "application/json"
        default: return "application/octet-stream"
        }
    }

    /// The Content-Security-Policy on the UI's pages. The scheme's own
    /// origin (displacer://app) is 'self'.
    static let csp = "default-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; connect-src 'self'"
}
