import Foundation
import Testing
@testable import Displacer

@Suite("AppRoutes")
struct AppRoutesTests {
    @Test("allows only listed routes, in any spelling of the method", arguments: [
        ("GET", "/v1/info", true),
        ("get", "/v1/info", true),
        ("POST", "/v1/info", false),
        ("GET", "/v1/projects/shop", true),
        ("GET", "/v1/projects/shop/logs", true),
        ("GET", "/v1/projects/", false),
        ("GET", "/v1/projects/shop/secrets", false),
        ("POST", "/v1/projects/shop.feat-login/sync", true),
        ("POST", "/v1/machines/devbox/drain", true),
        ("POST", "/v1/shutdown", false),
        ("GET", "/v1/events", false),
        ("GET", "/app/v1/stream", false),
        ("PUT", "/app/v1/settings", true),
    ])
    func allows_route_matchesTable(method: String, path: String, want: Bool) {
        #expect(AppRoutes.allows(method, path) == want)
    }

    @Test("refuses any path that could spell another route", arguments: [
        "/v1/projects/../shutdown",
        "/v1/projects/a/../../shutdown",
        "/v1//info",
        "/v1/projects/a%2Fb",
        "/v1/projects/a%2fb",
        "/v1/projects/a%5Cb",
    ])
    func allows_trickyPath_refused(path: String) {
        #expect(!AppRoutes.allows("GET", path))
    }

    @Test("tells API paths from the UI's files", arguments: [
        ("/v1/info", true),
        ("/app/v1/live", true),
        ("/", false),
        ("/assets/index.js", false),
        ("/v1", false),
    ])
    func isAPI_path_matchesTable(path: String, want: Bool) {
        #expect(AppRoutes.isAPI(path) == want)
    }

    @Test("serves a file that exists, index.html for the page's routes, nothing outside the root")
    func asset_paths_resolveUnderRoot() {
        let root = URL(fileURLWithPath: "/srv/ui", isDirectory: true)
        let files: Set<String> = ["/srv/ui/index.html", "/srv/ui/assets/app.js"]
        let isFile = { (u: URL) in files.contains(u.path) }
        let index = URL(fileURLWithPath: "/srv/ui/index.html")

        #expect(AppRoutes.asset("/", in: root, isFile: isFile) == index)
        #expect(AppRoutes.asset("/assets/app.js", in: root, isFile: isFile)?.path == "/srv/ui/assets/app.js")
        #expect(AppRoutes.asset("/p/shop/map", in: root, isFile: isFile) == index)
        #expect(AppRoutes.asset("/../etc/passwd", in: root, isFile: isFile) == nil)
        #expect(AppRoutes.asset("/assets/..\\..\\x", in: root, isFile: isFile) == nil)
    }

    @Test("names a file's Content-Type by its extension", arguments: [
        ("index.html", "text/html; charset=utf-8"),
        ("app.JS", "text/javascript; charset=utf-8"),
        ("app.css", "text/css; charset=utf-8"),
        ("mark.svg", "image/svg+xml"),
        ("face.woff2", "font/woff2"),
        ("app.js.map", "application/json"),
        ("blob.bin", "application/octet-stream"),
    ])
    func contentType_extension_matchesTable(name: String, want: String) {
        #expect(AppRoutes.contentType(URL(fileURLWithPath: "/srv/ui/" + name)) == want)
    }
}
