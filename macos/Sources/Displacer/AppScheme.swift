import Foundation
import WebKit

/// Serves `displacer://app/` to the window's web view: the UI's files from
/// the app bundle (or `DISPLACER_UI_DIR` in development), and the page's API
/// requests, carried to the daemon's socket when AppRoutes allows them. The
/// page sees one origin and never a network listener.
@MainActor
final class AppScheme: NSObject, WKURLSchemeHandler {
    nonisolated static let scheme = "displacer"
    nonisolated static let host = "app"
    nonisolated static let root = URL(string: "displacer://app/")!

    private let socketPath: String
    private let uiDir: URL
    /// Tasks WebKit hasn't stopped: answering a stopped task raises, so a
    /// reply that comes back after its page went away is dropped.
    private var live = Set<ObjectIdentifier>()

    init(socketPath: String = Locator.socketPath, uiDir: URL = AppScheme.uiDirectory) {
        self.socketPath = socketPath
        self.uiDir = uiDir
    }

    /// Where the UI's files are: `DISPLACER_UI_DIR` when set, for working on
    /// the UI against a built app, else Contents/Resources/ui in the bundle.
    nonisolated static var uiDirectory: URL {
        if let d = ProcessInfo.processInfo.environment["DISPLACER_UI_DIR"], !d.isEmpty {
            return URL(fileURLWithPath: (d as NSString).expandingTildeInPath, isDirectory: true)
        }
        return (Bundle.main.resourceURL ?? Bundle.main.bundleURL).appendingPathComponent("ui", isDirectory: true)
    }

    /// Whether u is a page or file of the app's own UI.
    nonisolated static func isApp(_ u: URL) -> Bool {
        u.scheme == scheme && u.host == host
    }

    /// One answer, built off the main thread and handed back to it.
    struct Reply: Sendable {
        var status: Int
        var headers: [String: String]
        var body: Data

        static func json(_ status: Int, error: String) -> Reply {
            let body = (try? JSONSerialization.data(withJSONObject: ["error": error])) ?? Data()
            return Reply(status: status, headers: ["Content-Type": "application/json"], body: body)
        }
    }

    func webView(_ webView: WKWebView, start task: any WKURLSchemeTask) {
        live.insert(ObjectIdentifier(task))
        guard let url = task.request.url, Self.isApp(url),
              let c = URLComponents(url: url, resolvingAgainstBaseURL: false)
        else { return finish(task, .json(404, error: "not found")) }
        let path = c.percentEncodedPath.isEmpty ? "/" : c.percentEncodedPath
        let work: @Sendable () -> Reply
        if AppRoutes.isAPI(path) {
            let method = (task.request.httpMethod ?? "GET").uppercased()
            guard AppRoutes.allows(method, path) else { return finish(task, .json(404, error: "not allowed")) }
            let target = path + (c.percentEncodedQuery.map { "?" + $0 } ?? "")
            let body = Self.body(of: task.request)
            let socketPath = socketPath
            work = { Self.forward(socketPath: socketPath, method: method, target: target, body: body) }
        } else {
            let uiDir = uiDir
            let decoded = c.path
            work = { Self.asset(decoded, in: uiDir) }
        }
        Task {
            let reply = await Task.detached(operation: work).value
            finish(task, reply)
        }
    }

    func webView(_ webView: WKWebView, stop task: any WKURLSchemeTask) {
        live.remove(ObjectIdentifier(task))
    }

    private func finish(_ task: any WKURLSchemeTask, _ reply: Reply) {
        guard live.remove(ObjectIdentifier(task)) != nil, let url = task.request.url else { return }
        var headers = reply.headers
        headers["Content-Length"] = String(reply.body.count)
        let resp = HTTPURLResponse(url: url, statusCode: reply.status, httpVersion: "HTTP/1.1", headerFields: headers)!
        task.didReceive(resp)
        task.didReceive(reply.body)
        task.didFinish()
    }

    /// The request's body: WebKit hands a fetch's body over whole, or as a
    /// stream for some kinds of body.
    nonisolated private static func body(of req: URLRequest) -> Data? {
        if let b = req.httpBody { return b }
        guard let s = req.httpBodyStream else { return nil }
        s.open()
        defer { s.close() }
        var out = Data()
        var buf = [UInt8](repeating: 0, count: 16 * 1024)
        while true {
            let n = s.read(&buf, maxLength: buf.count)
            if n <= 0 { break }
            out.append(buf, count: n)
        }
        return out
    }

    /// Carries one allowed request to the daemon and answers with its
    /// status, Content-Type and body. Blocks.
    nonisolated private static func forward(socketPath: String, method: String, target: String, body: Data?) -> Reply {
        do {
            // A machine's update waits for its agent to restart (up to
            // the daemon's three minutes). A project's actions (a move with
            // its data, a fork, a sync) take as long as their copies, so
            // they get what DaemonModel gives them: hanging up early would
            // show a move that is still going as failed.
            let wait: TimeInterval
            if target.hasPrefix("/v1/machines/") && target.hasSuffix("/update") {
                wait = 240
            } else if method == "POST" && target.hasPrefix("/v1/projects/") {
                wait = 900
            } else {
                wait = 30
            }
            let r = try UnixHTTP(socketPath: socketPath).request(method, target, body: body, timeout: wait)
            return Reply(status: r.status,
                         headers: ["Content-Type": r.headers["content-type"] ?? "application/json", "Cache-Control": "no-store"],
                         body: r.body)
        } catch {
            return .json(502, error: error.localizedDescription)
        }
    }

    /// One of the UI's files, or index.html for the page's own routes.
    /// Blocks.
    nonisolated private static func asset(_ path: String, in dir: URL) -> Reply {
        guard let file = AppRoutes.asset(path, in: dir, isFile: { u in
            var isDir: ObjCBool = false
            return FileManager.default.fileExists(atPath: u.path, isDirectory: &isDir) && !isDir.boolValue
        }) else { return .json(404, error: "not found") }
        guard let data = try? Data(contentsOf: file) else {
            return .json(404, error: "the app has no UI at \(dir.path)")
        }
        var headers = ["Content-Type": AppRoutes.contentType(file)]
        if file.pathExtension.lowercased() == "html" {
            headers["Content-Security-Policy"] = AppRoutes.csp
            headers["Cache-Control"] = "no-cache"
        }
        return Reply(status: 200, headers: headers, body: data)
    }
}
