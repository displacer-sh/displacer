import AppKit
import Combine
import SwiftUI

/// A short notice from the menu bar icon, pointing at it: it takes no
/// clicks and no focus, and fades after a moment unless it stays (hidden
/// or replaced by the next).
@MainActor
enum Notice {
    private static var panel: NSPanel?
    private static let model = NoticeModel()
    private static var fade: DispatchWorkItem?

    /// Shows a notice, replacing any showing now. It fades after 1.8
    /// seconds unless `stays`.
    static func show(_ title: String, detail: String?, stays: Bool = false) {
        fade?.cancel()
        let p = panel ?? make()
        panel = p
        let changed = model.title != title || model.detail != detail
        model.title = title
        model.detail = detail
        if changed || !p.isVisible {
            if let host = p.contentView as? NSHostingView<NoticeView> {
                host.layoutSubtreeIfNeeded()
                p.setContentSize(host.fittingSize)
            }
            place(p)
        }
        p.alphaValue = 1
        p.orderFrontRegardless()
        guard !stays else { return }
        let work = DispatchWorkItem { hide() }
        fade = work
        DispatchQueue.main.asyncAfter(deadline: .now() + 1.8, execute: work)
    }

    /// Under the menu bar icon, its point at the icon and the notice kept
    /// on screen; in the middle of the screen when the icon can't be found
    /// (hidden by the system, or behind the notch).
    private static func place(_ p: NSPanel) {
        let size = p.frame.size
        guard let icon = statusItemFrame(), let screen = NSScreen.screens.first(where: { $0.frame.intersects(icon) }) else {
            model.caret = nil
            relayout(p)
            let s = (NSScreen.main ?? NSScreen.screens[0]).visibleFrame
            p.setFrameOrigin(NSPoint(x: s.midX - p.frame.width / 2, y: s.midY - p.frame.height / 2))
            return
        }
        let edge: CGFloat = 8
        let x = min(max(icon.midX - size.width / 2, screen.frame.minX + edge), screen.frame.maxX - size.width - edge)
        model.caret = icon.midX - x
        relayout(p)
        p.setFrameOrigin(NSPoint(x: x, y: icon.minY - 4 - p.frame.height))
    }

    private static func relayout(_ p: NSPanel) {
        guard let host = p.contentView as? NSHostingView<NoticeView> else { return }
        host.layoutSubtreeIfNeeded()
        p.setContentSize(host.fittingSize)
    }

    /// The menu bar icon's frame on screen: the status bar window
    /// MenuBarExtra puts its label in, on the screen with the mouse.
    private static func statusItemFrame() -> NSRect? {
        let items = NSApp.windows.filter { $0.className.contains("NSStatusBarWindow") && $0.isVisible }
        let mouse = NSEvent.mouseLocation
        let onMouseScreen = items.first { w in
            NSScreen.screens.first { $0.frame.contains(mouse) }.map { $0.frame.intersects(w.frame) } ?? false
        }
        return (onMouseScreen ?? items.first)?.frame
    }

    /// Fades the notice out, if one is showing.
    static func hide() {
        fade?.cancel()
        guard let p = panel, p.isVisible else { return }
        NSAnimationContext.runAnimationGroup({ ctx in
            ctx.duration = 0.2
            p.animator().alphaValue = 0
        }, completionHandler: { MainActor.assumeIsolated { p.orderOut(nil) } })
    }

    private static func make() -> NSPanel {
        let p = NSPanel(contentRect: .zero, styleMask: [.borderless, .nonactivatingPanel], backing: .buffered, defer: true)
        p.isOpaque = false
        p.backgroundColor = .clear
        p.hasShadow = true
        p.level = .statusBar
        p.ignoresMouseEvents = true
        p.collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary, .transient]
        p.isReleasedWhenClosed = false
        p.contentView = NSHostingView(rootView: NoticeView(model: model))
        return p
    }
}

/// What the notice says, and where its point is.
final class NoticeModel: ObservableObject {
    @Published var title = ""
    @Published var detail: String?
    /// Where the point at the menu bar icon is, from the notice's left
    /// edge; nil draws no point.
    @Published var caret: CGFloat?
}

/// The notice's bubble: a title, an optional line, and a point at the icon.
struct NoticeView: View {
    @ObservedObject var model: NoticeModel

    var body: some View {
        let bubble = Bubble(caret: model.caret)
        VStack(spacing: 4) {
            Text(model.title).font(.system(size: 13, weight: .semibold)).foregroundStyle(H.text)
            if let detail = model.detail {
                Text(detail).font(.system(size: 12)).foregroundStyle(H.text2)
            }
        }
        .padding(.horizontal, 18)
        .padding(.vertical, 12)
        .padding(.top, model.caret == nil ? 0 : Bubble.point)
        .background(bubble.fill(H.pop))
        .overlay(bubble.stroke(H.popEdge))
    }
}

/// A rounded box with, given a caret, a point on its top edge there.
private struct Bubble: Shape {
    static let point: CGFloat = 7
    var caret: CGFloat?

    func path(in r: CGRect) -> Path {
        let top = caret == nil ? r.minY : r.minY + Self.point
        let body = CGRect(x: r.minX, y: top, width: r.width, height: r.maxY - top).insetBy(dx: 0.5, dy: 0.5)
        let box = Path(roundedRect: body, cornerRadius: 10)
        guard let caret else { return box }
        let x = min(max(caret, 18), r.width - 18)
        var tip = Path()
        tip.move(to: CGPoint(x: x - Self.point - 1, y: body.minY + 1))
        tip.addLine(to: CGPoint(x: x, y: r.minY + 0.5))
        tip.addLine(to: CGPoint(x: x + Self.point + 1, y: body.minY + 1))
        tip.closeSubpath()
        return box.union(tip)
    }
}
