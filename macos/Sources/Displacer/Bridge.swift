import AppKit
import UniformTypeIdentifiers
import WebKit

/// The "displacerApp" bridge: what the UI asks of the app it is shown in
/// (its Settings and the views), with a reply. Only the UI's own main
/// frame may ask. `get` answers the app's preferences and the ops it
/// supports; the page hides a control whose op isn't listed.
///
///   get                          {startAtLogin, daemonAtLogin, ops, error?}
///   startAtLogin {on}            the app as a login item (SMAppService)
///   daemonAtLogin {on}           the daemon's LaunchAgent (displacer daemon install/uninstall)
///   restartDaemon, stopDaemon    the daemon, through the CLI
///   reveal {path}                shows a file in the Finder
///   addFolder                    picks a compose project's folder and adds it (POST /v1/projects)
///   dragRegion {on}              the pointer is over the chrome row's empty part
///   installUpdate {appcast}      downloads the newest release in the feed the daemon named (Updater.swift)
///   restartToUpdate              quits, installs the downloaded release and relaunches
///
/// `get` also answers the app's `version` (X.Y.Z), its full `build`
/// version for `GET /app/v1/update?app=`, and `update`, where an install
/// is; installUpdate is listed in ops only when this build can install.
extension WebController: WKScriptMessageHandlerWithReply {
    static var ops: [String] {
        let base = ["get", "startAtLogin", "daemonAtLogin", "restartDaemon", "stopDaemon", "reveal", "addFolder", "dragRegion"]
        return AppUpdater.canInstall ? base + ["installUpdate", "restartToUpdate"] : base
    }

    func userContentController(_ controller: WKUserContentController,
                               didReceive message: WKScriptMessage) async -> (Any?, String?) {
        guard message.frameInfo.isMainFrame, let u = message.frameInfo.request.url, isInternal(u),
              let body = message.body as? [String: Any], let op = body["op"] as? String
        else { return (nil, "not allowed") }
        let on = (body["on"] as? Bool) ?? false
        switch op {
        case "get":
            break
        case "startAtLogin":
            loginItem.set(on)
        case "daemonAtLogin":
            do { _ = try await CLI.run(["daemon", on ? "install" : "uninstall"]) } catch { return (nil, error.localizedDescription) }
        case "restartDaemon":
            model.restartDaemon()
            return (["ok": true], nil)
        case "stopDaemon":
            model.stopDaemon()
            return (["ok": true], nil)
        case "reveal":
            guard let p = body["path"] as? String, !p.isEmpty else { return (nil, "no path") }
            let url = URL(fileURLWithPath: (p as NSString).expandingTildeInPath)
            guard FileManager.default.fileExists(atPath: url.path) else { return (nil, "\(p) doesn't exist") }
            NSWorkspace.shared.activateFileViewerSelecting([url])
            return (["ok": true], nil)
        case "addFolder":
            return await addFolder()
        case "installUpdate":
            guard let feed = body["appcast"] as? String, let u = URL(string: feed), u.scheme == "https" else {
                return (nil, "no https appcast")
            }
            updater.install(feed: feed)
        case "restartToUpdate":
            updater.restart()
        case "dragRegion":
            (webView as? DragWebView)?.overDragRegion = on
            return (nil, nil)
        default:
            return (nil, "unknown op")
        }
        var r: [String: Any] = ["startAtLogin": loginItem.enabled, "daemonAtLogin": Self.daemonAtLogin, "ops": Self.ops,
                                "version": AppUpdater.version, "build": AppUpdater.build, "update": updater.state]
        if let e = loginItem.error { r["error"] = e }
        return (r, nil)
    }

    /// Whether the daemon's LaunchAgent is installed (internal/daemon/service.go).
    static var daemonAtLogin: Bool {
        let dir = FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent("Library/LaunchAgents")
        return FileManager.default.fileExists(atPath: dir.appendingPathComponent("io.displacer.daemon.plist").path)
    }

    /// Asks for a folder with a compose file and adds it as a project:
    /// {project, instance} on success, {cancelled: true} if the person
    /// closed the panel.
    private func addFolder() async -> (Any?, String?) {
        let panel = NSOpenPanel()
        panel.canChooseDirectories = true
        panel.canChooseFiles = true
        panel.allowsMultipleSelection = false
        panel.allowedContentTypes = [UTType(filenameExtension: "yaml") ?? .data, UTType(filenameExtension: "yml") ?? .data, .folder]
        panel.message = "Choose a project folder with a compose file"
        panel.prompt = "Add"
        let resp: NSApplication.ModalResponse
        if let w = webView.window { resp = await panel.beginSheetModal(for: w) } else { resp = panel.runModal() }
        guard resp == .OK, let url = panel.url else { return (["cancelled": true], nil) }
        guard let file = Self.composeFile(url) else { return (nil, "no compose file in \(url.path)") }
        do {
            let id = try await model.addProject(file: file.path)
            return (["ok": true, "project": id], nil)
        } catch {
            return (nil, error.localizedDescription)
        }
    }

    /// The compose file at url, or in it (the names `displacer up` looks for).
    static func composeFile(_ url: URL) -> URL? {
        var dir: ObjCBool = false
        guard FileManager.default.fileExists(atPath: url.path, isDirectory: &dir) else { return nil }
        if !dir.boolValue { return url }
        return ["compose.yaml", "compose.yml", "docker-compose.yml", "docker-compose.yaml"]
            .map { url.appendingPathComponent($0) }
            .first { FileManager.default.fileExists(atPath: $0.path) }
    }
}
