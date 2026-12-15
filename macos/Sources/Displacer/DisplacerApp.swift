import AppKit
import ServiceManagement
import SwiftUI
import WebKit

/// The app: a menu bar item with its panel, and one window that shows the
/// app's UI.
///
/// The app's objects are plain properties rather than `@State`. `App.init`
/// runs once, and `@State` is a macro whose plugin ships only with Xcode,
/// not the command-line tools this builds with.
///
/// The window opens at 720×460 with its title bar. SwiftUI counts only what
/// is under the compact bar (38 pt), so its minimum height is 460 - 38. An
/// empty compact toolbar makes the title bar the UI's 40 pt chrome row, and
/// ``TrafficLights`` centres the window buttons in it. The page draws under
/// the bar, and the row's empty part drags the window (``DragWebView``).
///
/// At launch only the menu bar item shows, and the UI loads out of sight
/// (``WebController/preload()``) so the window opens on a drawn page.
/// `open Displacer.app --args --open-window` shows the window too.
///
/// Debug builds check for the shot harness (``Shots``) and the panel check
/// (``PanelCycle``) before the model starts, so neither touches a daemon.
/// The shot harness runs before the menu bar item shows, so it puts nothing
/// on screen.
@main
struct DisplacerApp: App {
    private let model: DaemonModel
    private let web: WebController
    private let loginItem = LoginItem()
    private let updater = AppUpdater()
    private let panel = PanelState()
    private let reach: Reachability
    @NSApplicationDelegateAdaptor(AppDelegate.self) private var delegate

    init() {
        #if DEBUG
        if Shots.renderIfAsked() { exit(0) }
        #endif
        model = DaemonModel()
        web = WebController(model: model, loginItem: loginItem, updater: updater)
        reach = Reachability(model: model)
        #if DEBUG
        if PanelCycle.asked { PanelCycle.run(model: model, reach: reach, panel: panel); return }
        #endif
        model.start()
        web.preload()
    }

    var body: some Scene {
        MenuBarExtra {
            PanelHost(model: model, web: web, reach: reach, panel: panel)
        } label: {
            MenuBarLabel(model: model, delegate: delegate)
        }
        .menuBarExtraStyle(.window)

        Window("displacer", id: "ui") {
            UIWindow(model: model, web: web, reach: reach, loginItem: loginItem)
                .frame(minWidth: 720, minHeight: 422)
                .toolbar { ToolbarItem(placement: .principal) { Color.clear.frame(width: 1, height: 1) } }
                .toolbarBackground(.hidden, for: .windowToolbar)
        }
        .defaultSize(width: 1000, height: 625)
        .windowStyle(.hiddenTitleBar)
        .windowToolbarStyle(.unifiedCompact(showsTitle: false))
        .defaultLaunchBehavior(CommandLine.arguments.contains("--open-window") ? .presented : .suppressed)
        .commands {
            CommandGroup(after: .toolbar) {
                Button("Back") { web.back() }.keyboardShortcut("[")
                Button("Forward") { web.forward() }.keyboardShortcut("]")
                Button("Reload Page") { web.reload() }.keyboardShortcut("r")
                Button("Show Daemon Log") { NSWorkspace.shared.open(Locator.daemonLog) }
            }
            CommandGroup(replacing: .appSettings) {
                SettingsCommand(web: web)
            }
        }
    }
}

/// The app's delegate. Clicking the Dock icon with no window open shows the
/// UI window. The Dock and app switcher follow the window (``AppPolicy``),
/// and quitting from the window only closes it (``AppQuit``).
///
/// At launch it registers the poster face for this process by reading
/// ``Poster/name``.
final class AppDelegate: NSObject, NSApplicationDelegate {
    /// Opens the UI window. ``MenuBarLabel`` sets it, since opening a window
    /// needs a view's environment.
    var openUI: (() -> Void)?

    func applicationDidFinishLaunching(_ notification: Notification) {
        MainActor.assumeIsolated {
            _ = Poster.name
            AppPolicy.start()
            AppQuit.start()
        }
    }

    /// The app menu's Quit closes the window and leaves the menu bar item;
    /// ⌘Q never gets here (AppQuit takes its key events).
    func applicationShouldTerminate(_ sender: NSApplication) -> NSApplication.TerminateReply {
        MainActor.assumeIsolated { AppQuit.shouldTerminate() }
    }

    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows: Bool) -> Bool {
        if !hasVisibleWindows, let openUI {
            openUI()
            return false
        }
        return true
    }
}

/// The menu bar icon: the Crescent in its state (idle, live, problem or
/// down). The icon alone says what needs a look, and the panel says what
/// changed since the person last looked. It's on screen for the app's whole
/// life, so it's where the Dock's reopen gets its way to open the window.
struct MenuBarLabel: View {
    let model: DaemonModel
    let delegate: AppDelegate
    @Environment(\.openWindow) private var openWindow

    var body: some View {
        let state = model.statusIcon
        Image(nsImage: StatusIcon.image(state))
        .accessibilityLabel("Displacer, " + state.rawValue)
        .onAppear { delegate.openUI = { [openWindow] in openWindow(id: "ui") } }
    }
}

/// The menu bar panel with its window-opening actions, which need the
/// environment.
struct PanelHost: View {
    let model: DaemonModel
    let web: WebController
    let reach: Reachability
    let panel: PanelState
    @Environment(\.openWindow) private var openWindow

    var body: some View {
        MenuPanel(model: model, reach: reach, panel: panel, updater: web.updater,
                  openUI: { path in
                      dismissPanel()
                      openWindow(id: "ui")
                      AppPolicy.windowOpened()
                      web.show(path: path)
                  })
    }

    /// Closes the menu bar panel, as choosing a menu item would. SwiftUI has
    /// no call for it; the panel is the key window while it is clicked.
    private func dismissPanel() {
        if let w = NSApp.keyWindow, w.className.contains("MenuBarExtra") || w.level == .popUpMenu || w.level == .statusBar {
            w.orderOut(nil)
        }
    }
}

/// The "Start at login" setting: this app as a login item (`SMAppService`).
/// It's off unless the person turns it on from the UI's Settings page,
/// through ``WebController``'s bridge, and it acts only when flipped.
@MainActor @Observable
final class LoginItem {
    /// Whether the app is registered as a login item now.
    private(set) var enabled = SMAppService.mainApp.status == .enabled
    /// Why the last change failed, if it did.
    private(set) var error: String?

    /// Registers the app as a login item, or unregisters it.
    func set(_ on: Bool) {
        do {
            if on { try SMAppService.mainApp.register() } else { try SMAppService.mainApp.unregister() }
            error = nil
        } catch {
            self.error = error.localizedDescription
        }
        enabled = SMAppService.mainApp.status == .enabled
    }
}

/// The window's content: the app's UI, or why it can't be shown
/// (``UnreachableView``).
struct UIWindow: View {
    let model: DaemonModel
    let web: WebController
    let reach: Reachability
    let loginItem: LoginItem

    var body: some View {
        ZStack(alignment: .topLeading) {
            WebViewHost(webView: web.webView)
            if let state = reach.state(webProblem: web.problem) {
                UnreachableView(state: state, model: model, reach: reach, loginItem: loginItem) { web.show() }
            }
        }
        .background(TrafficLights())
        .ignoresSafeArea()
        .navigationTitle(web.title)
        .onAppear {
            AppPolicy.windowOpened()
            web.windowOpened()
        }
        .onDisappear { web.windowClosed() }
    }
}

/// Puts the controller's one web view in the window, so the page survives
/// the window closing and opening again.
struct WebViewHost: NSViewRepresentable {
    let webView: WKWebView
    func makeNSView(context: Context) -> WKWebView { webView }
    func updateNSView(_ nsView: WKWebView, context: Context) {}
}

/// The Settings… command (⌘,): the UI's Settings page, with the app's own
/// preferences, in the window.
struct SettingsCommand: View {
    let web: WebController
    @Environment(\.openWindow) private var openWindow

    var body: some View {
        Button("Settings…") {
            openWindow(id: "ui")
            AppPolicy.windowOpened()
            web.show(path: "/settings")
        }
        .keyboardShortcut(",")
    }
}
