import AppKit
import SwiftUI

/// Displacer's mark, the Crescent: a solid disc, and behind it to the left
/// its afterimage in halftone dots, cut where the solid disc passes. Drawn
/// in the mark's own units (the disc at (40, 32) with radius 17; the dots
/// cut by a circle of 18.6 around it) and scaled to fill the rect it is
/// drawn in, keeping its proportions.
struct CrescentMark: Shape {
    enum Part { case all, disc, dots }
    var part: Part = .all

    func path(in rect: CGRect) -> Path {
        let s = min(rect.width / Self.box.width, rect.height / Self.box.height)
        let fit = CGAffineTransform(translationX: -Self.box.midX, y: -Self.box.midY)
            .concatenating(CGAffineTransform(scaleX: s, y: s))
            .concatenating(CGAffineTransform(translationX: rect.midX, y: rect.midY))
        switch part {
        case .all: return Self.ink.applying(fit)
        case .disc: return Self.disc.applying(fit)
        case .dots: return Self.dots.applying(fit)
        }
    }

    /// The ink's bounds in the mark's units.
    static let box = CGRect(x: 5.4, y: 14.8, width: 51.6, height: 34.4)

    static let disc = Path(ellipseIn: CGRect(x: 23, y: 15, width: 34, height: 34))

    /// The halftone, each dot (x, y, radius), less what the cut takes.
    static let dots: Path = {
        var p = Path()
        for (x, y, r) in dotList { p.addEllipse(in: CGRect(x: x - r, y: y - r, width: 2 * r, height: 2 * r)) }
        let cut = Path(ellipseIn: CGRect(x: 40 - 18.6, y: 32 - 18.6, width: 37.2, height: 37.2))
        return Path(p.cgPath.subtracting(cut.cgPath))
    }()

    static let ink: Path = Path(dots.cgPath.union(disc.cgPath))

    private static let dotList: [(CGFloat, CGFloat, CGFloat)] = [
        (22.0, 32.0, 1.27), (18.54, 30.0, 1.13), (22.0, 28.0, 1.27), (25.46, 30.0, 1.42),
        (25.46, 34.0, 1.42), (22.0, 36.0, 1.27), (18.54, 34.0, 1.13), (14.0, 32.0, 0.93),
        (15.07, 28.0, 0.98), (18.0, 25.07, 1.1), (22.0, 24.0, 1.27), (26.0, 25.07, 1.45),
        (28.93, 28.0, 1.57), (30.0, 32.0, 1.62), (28.93, 36.0, 1.57), (26.0, 38.93, 1.45),
        (22.0, 40.0, 1.28), (18.0, 38.93, 1.1), (15.07, 36.0, 0.98), (10.18, 29.92, 0.77),
        (11.61, 26.0, 0.83), (14.29, 22.81, 0.95), (17.9, 20.72, 1.1), (22.0, 20.0, 1.27),
        (26.1, 20.72, 1.45), (29.71, 22.81, 1.6), (32.39, 26.0, 1.72), (33.82, 29.92, 1.78),
        (33.82, 34.08, 1.78), (32.39, 38.0, 1.72), (29.71, 41.19, 1.6), (26.1, 43.28, 1.45),
        (22.0, 44.0, 1.28), (17.9, 43.28, 1.1), (14.29, 41.19, 0.95), (11.61, 38.0, 0.83),
        (10.18, 34.08, 0.77), (6.0, 32.0, 0.59), (6.5, 28.02, 0.61), (7.98, 24.29, 0.68),
        (10.34, 21.05, 0.78), (13.43, 18.49, 0.91), (17.06, 16.78, 1.06), (21.0, 16.03, 1.23),
        (25.0, 16.28, 1.4), (28.81, 17.52, 1.57), (32.2, 19.67, 1.71), (34.94, 22.6, 1.83),
        (36.88, 26.11, 1.91), (37.87, 29.99, 1.95), (37.87, 34.01, 1.95), (36.88, 37.89, 1.91),
        (34.94, 41.4, 1.83), (32.2, 44.33, 1.71), (28.81, 46.48, 1.57), (25.0, 47.72, 1.4),
        (21.0, 47.97, 1.23), (17.06, 47.22, 1.06), (13.43, 45.51, 0.91), (10.34, 42.95, 0.78),
        (7.98, 39.71, 0.68), (6.5, 35.98, 0.61),
    ]
}

/// The mark in its two colours: the disc in ink, the afterimage in the accent.
struct CrescentLogo: View {
    var disc: Color
    var dots: Color
    var body: some View {
        ZStack {
            CrescentMark(part: .dots).fill(dots)
            CrescentMark(part: .disc).fill(disc)
        }
    }
}

/// The status item's image: the mark as a template image (one colour,
/// alpha only), 24×16 pt in every state so the item never jumps. Badges sit
/// at the top right, knocked out of the mark with a 1 pt gap so they read
/// on any menu bar.
enum StatusIcon: String, CaseIterable {
    case idle, live, problem, down

    /// The template image for a state, drawn once and kept.
    @MainActor
    static func image(_ state: StatusIcon) -> NSImage {
        if let img = cache[state] { return img }
        let img = NSImage(size: NSSize(width: 24, height: 16), flipped: true) { _ in
            guard let ctx = NSGraphicsContext.current?.cgContext else { return false }
            state.draw(in: ctx)
            return true
        }
        img.isTemplate = true
        img.accessibilityDescription = "Displacer, \(state.rawValue)"
        cache[state] = img
        return img
    }

    @MainActor private static var cache: [StatusIcon: NSImage] = [:]

    /// Draws in a flipped 24×16 pt context: the mark 14 pt tall, centred,
    /// with a gap knocked out of it around the state's badge.
    func draw(in ctx: CGContext) {
        let mark = CrescentMark().path(in: CGRect(x: 1, y: 1, width: 22, height: 14)).cgPath
        ctx.setFillColor(NSColor.black.cgColor)
        ctx.addPath(mark)
        ctx.fillPath()
        ctx.setBlendMode(.clear)
        switch self {
        case .idle:
            break
        case .live:
            ctx.fillEllipse(in: CGRect(x: 17.2, y: -0.4, width: 7.2, height: 7.2))
        case .problem:
            ctx.fill(CGRect(x: 18.6, y: 0, width: 5.4, height: 16))
        case .down:
            ctx.setLineWidth(4.2)
            ctx.move(to: CGPoint(x: 0.5, y: 0.5))
            ctx.addLine(to: CGPoint(x: 23.5, y: 15.5))
            ctx.strokePath()
        }
        ctx.setBlendMode(.normal)
        switch self {
        case .idle:
            break
        case .live:
            ctx.fillEllipse(in: CGRect(x: 18.4, y: 0.8, width: 4.8, height: 4.8))
        case .problem:
            ctx.fill(CGRect(x: 20.3, y: 1, width: 2, height: 9))
            ctx.fill(CGRect(x: 20.3, y: 12, width: 2, height: 2))
        case .down:
            ctx.setStrokeColor(NSColor.black.cgColor)
            ctx.setLineWidth(1.6)
            ctx.move(to: CGPoint(x: 0.5, y: 0.5))
            ctx.addLine(to: CGPoint(x: 23.5, y: 15.5))
            ctx.strokePath()
        }
    }
}
