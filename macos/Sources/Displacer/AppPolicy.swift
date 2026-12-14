import AppKit

/// The app is in the Dock and the app switcher (⌘Tab) only while its
/// window is open: LSUIElement keeps it out at launch (no Dock flash), a
/// window opening makes it .regular (with its main menu) and brings it
/// forward, and the last one closing makes it .accessory again. A
/// minimised or full-screen window still counts as open. The menu bar
/// panel is not a window here.
@MainActor
enum AppPolicy {
    private static var observers: [NSObjectProtocol] = []
    /// DISPLACER_APP_DEBUG=1 logs each switch to stderr.
    private static let debug = ProcessInfo.processInfo.environment["DISPLACER_APP_DEBUG"] == "1"

    /// Watches windows closing and becoming key; call once at launch. A
    /// closing window is still visible when its notification comes, so the
    /// policy is decided on the next turn of the main queue, after it goes.
    static func start() {
        guard observers.isEmpty else { return }
        let nc = NotificationCenter.default
        observers.append(nc.addObserver(forName: NSWindow.willCloseNotification, object: nil, queue: .main) { n in
            let closing = n.object as? NSWindow
            MainActor.assumeIsolated {
                DispatchQueue.main.async { sync(excluding: closing) }
            }
        })
        observers.append(nc.addObserver(forName: NSWindow.didBecomeKeyNotification, object: nil, queue: .main) { n in
            let w = n.object as? NSWindow
            MainActor.assumeIsolated { if let w, isAppWindow(w) { set(.regular) } }
        })
    }

    /// A window was opened or brought back: into the Dock, and forward.
    /// The window is raised and made key on the next turn of the main
    /// queue, once the switch to .regular has taken and the menu bar panel
    /// has gone, so an open window comes to the front too.
    static func windowOpened() {
        set(.regular)
        NSApp.activate()
        DispatchQueue.main.async { MainActor.assumeIsolated { raise() } }
    }

    /// Brings the app's window to the front as the key window, out of the
    /// Dock if it was minimised, and the app with it.
    private static func raise() {
        guard let w = NSApp.windows.first(where: { isAppWindow($0) && ($0.isVisible || $0.isMiniaturized) }) else { return }
        if w.isMiniaturized { w.deminiaturize(nil) }
        w.makeKeyAndOrderFront(nil)
        w.orderFrontRegardless()
        NSApp.activate()
    }

    /// Makes the app `.accessory` once no app window is left open (visible
    /// or minimised), and `.regular` while one is.
    static func sync(excluding closing: NSWindow? = nil) {
        let open = NSApp.windows.contains { $0 !== closing && isAppWindow($0) && ($0.isVisible || $0.isMiniaturized) }
        set(open ? .regular : .accessory)
    }

    /// A window of the app's own (the main window, and any other titled
    /// one), not the menu bar panel or the status item's.
    static func isAppWindow(_ w: NSWindow) -> Bool {
        let cls = w.className
        if cls.contains("MenuBarExtra") || cls.contains("StatusBar") || cls.contains("NSPopupMenu") { return false }
        if w.level == .popUpMenu || w.level == .statusBar { return false }
        return w.styleMask.contains(.titled)
    }

    private static func set(_ p: NSApplication.ActivationPolicy) {
        guard NSApp.activationPolicy() != p else { return }
        NSApp.setActivationPolicy(p)
        if debug {
            let now = NSRunningApplication.current.activationPolicy
            FileHandle.standardError.write(Data("displacer app: activation policy \(p == .regular ? "regular" : "accessory") (running app reports \(now.rawValue))\n".utf8))
        }
    }
}
