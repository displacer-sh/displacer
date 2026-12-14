import AppKit
import Carbon.HIToolbox

/// What quitting does. The window is one view of a menu bar app, so ⌘Q,
/// or Quit chosen from the app menu, closes the window and leaves
/// Displacer running in the menu bar, with a notice that says so. The menu
/// bar panel's Quit Displacer quits, as do the Dock's Quit, logging out
/// and a script's quit event.
///
/// ⌘Q is taken from its key events before the menu sees it, and the
/// window closes when Q comes up: closed on the key-down, the app behind
/// would come forward while ⌘Q is still held and its key repeat would
/// quit that app.
@MainActor
enum AppQuit {
    private static var quitting = false
    private static var monitor: Any?
    private static var down = false

    /// Watches ⌘Q; call once at launch.
    static func start() {
        guard monitor == nil else { return }
        monitor = NSEvent.addLocalMonitorForEvents(matching: [.keyDown, .keyUp]) { e in
            let k = Key(code: e.keyCode, down: e.type == .keyDown, command: e.modifierFlags.contains(.command))
            return MainActor.assumeIsolated { handle(k) } ? nil : e
        }
    }

    /// Quits everything: the menu bar panel's Quit Displacer.
    static func all() {
        quitting = true
        NSApp.terminate(nil)
    }

    /// The decision behind applicationShouldTerminate, for quits other
    /// than ⌘Q (which never reaches the menu).
    static func shouldTerminate() -> NSApplication.TerminateReply {
        if quitting || fromAppleEvent() { return .terminateNow }
        leaveToMenuBar()
        return .terminateCancel
    }

    /// A key event's parts AppQuit reads.
    private struct Key: Sendable {
        let code: UInt16
        let down, command: Bool
    }

    /// Takes ⌘Q's events (and Q's, once ⌘Q is down, so letting go of ⌘
    /// first types nothing); true when one was taken.
    private static func handle(_ k: Key) -> Bool {
        guard k.code == UInt16(kVK_ANSI_Q) else { return false }
        if k.down {
            guard k.command || down else { return false }
            down = true
            return true
        }
        guard down else { return false }
        down = false
        leaveToMenuBar()
        return true
    }

    private static func leaveToMenuBar() {
        for w in NSApp.windows where AppPolicy.isAppWindow(w) && (w.isVisible || w.isMiniaturized) {
            w.close()
        }
        Notice.show("Displacer is still running", detail: "Quit it from the menu bar")
    }

    /// A quit Apple event: the Dock's Quit, logging out, shutting down,
    /// `osascript -e 'quit app "Displacer"'`.
    private static func fromAppleEvent() -> Bool {
        guard let e = NSAppleEventManager.shared().currentAppleEvent else { return false }
        return e.eventClass == AEEventClass(kCoreEventClass) && e.eventID == AEEventID(kAEQuitApplication)
    }
}
