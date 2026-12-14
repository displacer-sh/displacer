import AppKit
import SwiftUI

/// Keeps the window's traffic lights centred in the UI's 40 pt chrome
/// row (`--chrome-h` in ui/src/styles/frame.css), 13 pt from the left. The
/// empty compact toolbar makes the title bar about 38 pt, which leaves them
/// 1.25 pt high. AppKit lays the buttons out again on resize, full screen
/// and key changes, so they're put back each time their frame changes.
struct TrafficLights: NSViewRepresentable {
    /// The height of the UI's chrome row.
    static let band: CGFloat = 40
    /// The close button's distance from the window's left edge.
    static let left: CGFloat = 13

    func makeNSView(context: Context) -> NSView {
        let v = NSView()
        DispatchQueue.main.async { if let w = v.window { context.coordinator.attach(w) } }
        return v
    }

    func updateNSView(_ v: NSView, context: Context) {
        if let w = v.window { context.coordinator.attach(w) }
    }

    func makeCoordinator() -> Coordinator { Coordinator() }

    /// Watches one window and puts its buttons back when AppKit moves them.
    @MainActor final class Coordinator {
        private weak var window: NSWindow?
        private var observers: [NSObjectProtocol] = []
        private var placing = false

        func attach(_ w: NSWindow) {
            guard w !== window else { return }
            window = w
            observers.forEach(NotificationCenter.default.removeObserver)
            observers = []
            let names: [Notification.Name] = [NSWindow.didResizeNotification, NSWindow.didEndLiveResizeNotification,
                                              NSWindow.didExitFullScreenNotification, NSWindow.didBecomeKeyNotification,
                                              NSWindow.didResignKeyNotification]
            for n in names {
                observers.append(NotificationCenter.default.addObserver(forName: n, object: w, queue: .main) { [weak self] _ in
                    MainActor.assumeIsolated { self?.place() }
                })
            }
            for b in buttons(w) {
                b.postsFrameChangedNotifications = true
                observers.append(NotificationCenter.default.addObserver(forName: NSView.frameDidChangeNotification, object: b, queue: .main) { [weak self] _ in
                    MainActor.assumeIsolated { self?.place() }
                })
            }
            place()
        }

        private func buttons(_ w: NSWindow) -> [NSButton] {
            [.closeButton, .miniaturizeButton, .zoomButton].compactMap { w.standardWindowButton($0) }
        }

        /// Centres each button on the band's middle, keeping AppKit's
        /// spacing between them. In full screen the title bar is the
        /// system's, so the buttons are left alone.
        ///
        /// Window coordinates run up from the bottom, so the band's middle
        /// is `band / 2` below the window's height. A button's origin is
        /// the corner its superview counts from, which depends on whether
        /// the superview is flipped.
        func place() {
            guard !placing, let w = window, !w.styleMask.contains(.fullScreen) else { return }
            placing = true
            defer { placing = false }
            let bs = buttons(w)
            guard let first = bs.first, let sup = first.superview else { return }
            let dx = TrafficLights.left - first.frame.minX
            for b in bs {
                let mid = w.frame.height - TrafficLights.band / 2
                let corner = sup.isFlipped ? mid + b.frame.height / 2 : mid - b.frame.height / 2
                let y = sup.convert(NSPoint(x: 0, y: corner), from: nil).y
                let o = NSPoint(x: (b.frame.minX + dx).rounded(), y: y.rounded())
                if b.frame.origin != o { b.setFrameOrigin(o) }
            }
        }
    }
}

/// A strip that moves the window when dragged, and zooms it on a double
/// click, as a title bar does: for the window's native screens, where no
/// web page says where its band is.
struct WindowDragStrip: NSViewRepresentable {
    func makeNSView(context: Context) -> NSView { DragView() }
    func updateNSView(_ v: NSView, context: Context) {}

    final class DragView: NSView {
        override var mouseDownCanMoveWindow: Bool { true }
        override func mouseDown(with event: NSEvent) {
            if event.clickCount == 2 { window?.performZoom(nil) } else { window?.performDrag(with: event) }
        }
    }
}
