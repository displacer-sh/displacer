import AppKit
import Observation
import WebKit

/// Drives the window's web view: it shows the UI from the app bundle, at
/// `displacer://app/` (AppScheme), which carries the page's requests to the
/// daemon's socket, with the daemon's events pushed to it (AppEvents). Every
/// link that leaves the UI (a service's *.localhost URL, docs) goes to the
/// default browser.
///
/// The page is marked as shown in the Mac app (`data-app="mac"` on its root
/// element), so its Settings shows the app's own preferences, which it sets
/// through the "displacerApp" bridge. The web view draws no background, so
/// there's no white flash in dark mode. The UI routes inside the page, which
/// fires no `didFinish`, so the page's title is followed as it changes.
///
/// The page loads at launch (``preload()``), with the window still closed,
/// so opening the window shows a page already drawn rather than waiting for
/// WebKit to start and the UI to load. If WebKit ends the page's process
/// while the window is closed, the page loads again at once, so it's ready
/// the next time too. DISPLACER_APP_DEBUG=1 logs how long each load takes.
@MainActor @Observable
final class WebController: NSObject {
    /// Nothing of the page's is written to disk.
    private static let store = WKWebsiteDataStore.nonPersistent()

    /// The window's one web view, kept while the window is closed.
    @ObservationIgnored let webView: WKWebView
    @ObservationIgnored let model: DaemonModel
    @ObservationIgnored let loginItem: LoginItem
    @ObservationIgnored let updater: AppUpdater

    /// What to show instead of the page, when there is no page to show.
    private(set) var problem: String?
    /// The page's title, for the window.
    private(set) var title = "displacer"

    @ObservationIgnored private let events: AppEvents
    @ObservationIgnored private var titleWatch: NSKeyValueObservation?
    /// When the load now under way started, for the debug log.
    @ObservationIgnored private var loadStarted: Date?
    private static let debug = ProcessInfo.processInfo.environment["DISPLACER_APP_DEBUG"] == "1"

    /// The window is in full screen. The page then drops the gap it keeps
    /// for the window buttons, which full screen hides (the `fullscreen`
    /// class on its root element).
    private var fullScreen = false

    init(model: DaemonModel, loginItem: LoginItem, updater: AppUpdater) {
        self.model = model
        self.loginItem = loginItem
        self.updater = updater
        events = AppEvents(model: model)
        let conf = WKWebViewConfiguration()
        conf.websiteDataStore = Self.store
        conf.setURLSchemeHandler(AppScheme(), forURLScheme: AppScheme.scheme)
        conf.userContentController.addUserScript(WKUserScript(
            source: "document.documentElement.dataset.app = 'mac';",
            injectionTime: .atDocumentStart, forMainFrameOnly: true))
        webView = DragWebView(frame: .zero, configuration: conf)
        super.init()
        conf.userContentController.addScriptMessageHandler(self, contentWorld: .page, name: "displacerApp")
        updater.onChange = { [weak self] in self?.sendUpdateState() }
        webView.navigationDelegate = self
        webView.uiDelegate = self
        webView.allowsBackForwardNavigationGestures = true
        webView.allowsLinkPreview = false // a force click on a link previews it in a popover, as Safari does
        webView.setValue(false, forKey: "drawsBackground")
        titleWatch = webView.observe(\.title, options: [.new]) { [weak self] _, change in
            let t = change.newValue ?? nil
            Task { @MainActor in
                guard let self else { return }
                self.title = t.flatMap { $0.isEmpty ? nil : $0 } ?? "displacer"
            }
        }
        for (name, on) in [(NSWindow.didEnterFullScreenNotification, true), (NSWindow.didExitFullScreenNotification, false)] {
            NotificationCenter.default.addObserver(forName: name, object: nil, queue: .main) { [weak self] n in
                let w = n.object as? NSWindow
                MainActor.assumeIsolated {
                    guard let self, let w, w === self.webView.window else { return }
                    self.fullScreen = on
                    self.markFullScreen()
                }
            }
        }
    }

    /// Tells the page where an update's install is, as an `appUpdate`
    /// message to `window.displacer.receive` (ui/src/host/README.md).
    private func sendUpdateState() {
        var m = updater.state
        m["type"] = "appUpdate"
        webView.callAsyncJavaScript("window.displacer && window.displacer.receive(m)",
                                    arguments: ["m": m], in: nil, in: .page, completionHandler: nil)
    }

    /// Tells the page whether the window is in full screen.
    private func markFullScreen() {
        webView.evaluateJavaScript("document.documentElement.classList.toggle('fullscreen', \(fullScreen))")
    }

    /// The UI's path now showing.
    private var currentPath: String {
        guard let u = webView.url, AppScheme.isApp(u) else { return "/" }
        return u.path + (u.query.map { "?" + $0 } ?? "")
    }

    /// Shows `path` of the UI, or the path now showing.
    func show(path: String? = nil) {
        let path = path ?? (webView.url == nil ? "/" : currentPath)
        problem = nil
        events.start(webView)
        load(path)
    }

    /// Loads the UI with the window closed, so it's drawn by the time the
    /// window opens. It hands the page no events until the window opens.
    func preload() {
        if webView.url == nil { load("/") }
    }

    private func load(_ path: String) {
        guard let u = URL(string: path, relativeTo: AppScheme.root) else { return }
        loadStarted = Date()
        model.setPageLoaded(false)
        log("loading \(path)")
        webView.load(URLRequest(url: u))
    }

    private func log(_ s: String) {
        guard Self.debug else { return }
        FileHandle.standardError.write(Data("displacer app: \(s)\n".utf8))
    }

    /// The window opened again: shows the UI if it never loaded, else picks
    /// the event stream back up.
    func windowOpened() {
        if webView.url == nil { show() } else { events.start(webView) }
    }

    /// The window closed: nothing needs the daemon's events.
    func windowClosed() {
        events.stop()
    }

    /// ⌘[ and ⌘]: through the page's own history (window.displacer, which
    /// keeps whether forward has anywhere to go), else the web view's.
    func back() { step("back") }
    func forward() { step("forward") }

    private func step(_ dir: String) {
        let js = """
            window.displacer && typeof window.displacer.\(dir) === 'function' ? (window.displacer.\(dir)(), true) : false
            """
        webView.evaluateJavaScript(js) { [weak self] r, _ in
            MainActor.assumeIsolated {
                guard (r as? Bool) != true, let w = self?.webView else { return }
                if dir == "back" { w.goBack() } else { w.goForward() }
            }
        }
    }

    /// Reloads the page, or shows the UI again after a problem.
    func reload() {
        if problem != nil || webView.url == nil { show() } else { webView.reload() }
    }

    /// Whether u is the UI from the bundle, rather than somewhere it links to.
    func isInternal(_ u: URL) -> Bool { AppScheme.isApp(u) }
}

extension WebController: WKNavigationDelegate, WKUIDelegate {
    /// Lets the UI's own pages and its subframes load, and sends any other
    /// main-frame navigation to the default browser.
    func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction) async -> WKNavigationActionPolicy {
        guard let u = action.request.url else { return .cancel }
        if isInternal(u) || u.scheme == "about" { return .allow }
        if action.targetFrame?.isMainFrame == false { return .allow }
        NSWorkspace.shared.open(u)
        return .cancel
    }

    func webView(_ webView: WKWebView, didCommit navigation: WKNavigation!) {
        if fullScreen { markFullScreen() }
    }

    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
        if let t = loadStarted {
            log("page loaded in \(Int(Date().timeIntervalSince(t) * 1000)) ms")
            loadStarted = nil
        }
        if let u = webView.url, isInternal(u) { model.setPageLoaded(true) }
    }

    /// WebKit ended the page's process, as it may for a page out of sight:
    /// the page loads again now, where it was, rather than when the window
    /// next opens.
    func webViewWebContentProcessDidTerminate(_ webView: WKWebView) {
        log("web content process ended; loading again")
        load(webView.url.map { _ in currentPath } ?? "/")
    }

    /// Shows why the UI didn't load. A cancelled load, or WebKit's 102
    /// ("frame load interrupted") for a navigation the policy above sent to
    /// the browser, is no failure.
    func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) {
        let e = error as NSError
        if e.domain == NSURLErrorDomain, e.code == NSURLErrorCancelled { return }
        if e.domain == "WebKitErrorDomain", e.code == 102 { return }
        problem = model.running ? "Couldn't open Displacer’s window: \(error.localizedDescription)" : "The displacer daemon is not running."
    }

    /// target=_blank and window.open: the UI's own pages load here, anything
    /// else in the browser.
    func webView(_ webView: WKWebView, createWebViewWith configuration: WKWebViewConfiguration,
                 for action: WKNavigationAction, windowFeatures: WKWindowFeatures) -> WKWebView? {
        if let u = action.request.url {
            if isInternal(u) { webView.load(action.request) } else { NSWorkspace.shared.open(u) }
        }
        return nil
    }
}

/// The web view, which moves the window when pressed where the page says
/// it is title bar (the page reports it as the pointer moves): a drag, or
/// a zoom on a double click, as a title bar would. WebKit ignores
/// -webkit-app-region, and a drag can't start from an async message.
final class DragWebView: WKWebView {
    /// The pointer is over the page's title bar region, as the page last said.
    var overDragRegion = false

    override func mouseDown(with event: NSEvent) {
        guard overDragRegion, let window else { return super.mouseDown(with: event) }
        if event.clickCount == 2 {
            window.performZoom(nil)
        } else {
            window.performDrag(with: event)
        }
    }

    /// WebKit's context menu is a browser's (Open Link, Download Linked
    /// File, Share, Inspect Element) and the UI renders none of its own, so
    /// only the editing commands a native text field offers are kept: in a
    /// field, or on text the page lets you select. Anywhere else no menu
    /// opens.
    override func willOpenMenu(_ menu: NSMenu, with event: NSEvent) {
        let keep: Set<String> = ["WKMenuItemIdentifierCut", "WKMenuItemIdentifierCopy", "WKMenuItemIdentifierPaste"]
        for item in menu.items.reversed() where !keep.contains(item.identifier?.rawValue ?? "") {
            menu.removeItem(item)
        }
        super.willOpenMenu(menu, with: event)
    }

    /// The UI takes no drops, and a file dropped on a web view is opened as
    /// a page would be: it would leave the app for the file's own app.
    override func registerForDraggedTypes(_ newTypes: [NSPasteboard.PasteboardType]) {}
}
