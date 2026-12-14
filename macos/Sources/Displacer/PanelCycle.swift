#if DEBUG
import AppKit
import SwiftUI

/// The panel's window check, debug builds only: `Displacer --panel-cycle`
/// runs the real menu bar panel on the shot harness's states (``Shots``)
/// for `PANEL_CYCLE_SECONDS` (60).
///
/// It switches state in bursts, as the daemon's events come: most switches
/// follow within a frame or two, and every few settle. While the panel is
/// open it checks, after each burst, that the window hugs the content under
/// the menu bar. Some checks first give the window a stale, taller frame, as
/// SwiftUI restoring an old one would, which the panel's own fit must undo.
///
/// It prints each check and exits 1 if any failed. Open and close the panel
/// by hand meanwhile: the status item is the system's (NSSceneStatusItem),
/// and a click from inside the app doesn't open it. Run it with
/// `DISPLACER_CONFIG_DIR` pointing somewhere empty so it touches no daemon.
@MainActor
enum PanelCycle {
    /// Whether the app was started with `--panel-cycle`.
    static var asked: Bool { CommandLine.arguments.contains("--panel-cycle") }

    /// Runs the check until its time is up, then exits the process.
    static func run(model: DaemonModel, reach: Reachability, panel: PanelState) {
        setvbuf(stdout, nil, _IOLBF, 0)
        let states = Shots.panelStates()
        let seconds = Double(ProcessInfo.processInfo.environment["PANEL_CYCLE_SECONDS"] ?? "") ?? 60
        Task { @MainActor in
            let end = Date().addingTimeInterval(seconds)
            var i = 0, bad = 0, checked = 0
            while Date() < end {
                let (name, f, log) = states[i % states.count]
                model.load(f)
                reach.load(log: log, binary: "0.9.4 (a1c3f2e, 2026-12-12)")
                i += 1
                if Int.random(in: 0..<4) > 0 {
                    try? await Task.sleep(for: .milliseconds(Int.random(in: 0...40)))
                    continue
                }
                try? await Task.sleep(for: .milliseconds(700))
                if let r = check(name, panel) { checked += 1; if !r { bad += 1 } }
                if let w = panel.window, w.isVisible, Bool.random() {
                    var f = w.frame
                    f.size.height += 200; f.origin.y -= 230
                    w.setFrame(f, display: true)
                    try? await Task.sleep(for: .milliseconds(300))
                    if let r = check(name + " after a stale frame", panel) { checked += 1; if !r { bad += 1 } }
                }
            }
            print("panel-cycle: \(checked) checked, \(bad) bad")
            exit(bad == 0 ? 0 : 1)
        }
    }

    /// Whether the open panel's window is the content's height with its top
    /// under the menu bar, printed either way; nil while it is closed.
    private static func check(_ label: String, _ panel: PanelState) -> Bool? {
        guard let w = panel.window, w.isVisible else { return nil }
        guard let screen = w.screen ?? NSScreen.main else { return false }
        let content = w.contentRect(forFrameRect: w.frame).height
        let top = screen.visibleFrame.maxY
        let ok = abs(content - panel.contentHeight) < 0.5 && abs(w.frame.maxY - top) < 0.5
        print(String(format: "%@ %@: window %.1f content %.1f, top %.1f menu bar %.1f",
                     ok ? "ok " : "BAD", label, content, panel.contentHeight, w.frame.maxY, top))
        return ok
    }
}
#endif
