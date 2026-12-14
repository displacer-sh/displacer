import AppKit
import SwiftUI

/// A colour for a glyph: one hex in each appearance (the same in both for
/// the always-dark panel).
struct Tint: Hashable {
    let dark: UInt32
    let light: UInt32
    init(_ both: UInt32) { dark = both; light = both }
    init(dark: UInt32, light: UInt32) { self.dark = dark; self.light = light }

    static let text = Tint(dark: 0xedefee, light: 0x222222)
    static let text2 = Tint(dark: 0xbcbdbc, light: 0x5a5a5a)
    static let displacer = Tint(dark: 0xffa663, light: 0x9e4b00)
    static let bad = Tint(dark: 0xe06060, light: 0x8c1733)
    static let ok = Tint(dark: 0x00ac44, light: 0x077045)
}

/// One of the UI's drawings (GlyphSVG), drawn at `size` points in
/// `tint`. Isometric icons ("project.iso") fill their hidden faces with
/// `surface`, the colour behind them, as the pages do.
struct Glyph: View {
    let name: String
    var size: CGFloat = 16
    var tint: Tint = .text2
    var surface: Tint = Tint(dark: 0x1d1f1e, light: 0xf0f0f0)
    @Environment(\.colorScheme) private var scheme

    init(_ name: String, size: CGFloat = 16, tint: Tint = .text2, surface: Tint = Tint(dark: 0x1d1f1e, light: 0xf0f0f0)) {
        self.name = name
        self.size = size
        self.tint = tint
        self.surface = surface
    }

    var body: some View {
        let dark = scheme == .dark
        if let img = GlyphCache.image(name, color: dark ? tint.dark : tint.light, surface: dark ? surface.dark : surface.light, dark: dark) {
            Image(nsImage: img)
                .resizable()
                .interpolation(.high)
                .aspectRatio(contentMode: .fit)
                .frame(width: size, height: size)
                .accessibilityHidden(true)
        } else {
            Color.clear.frame(width: size, height: size)
        }
    }
}

/// The glyphs drawn so far, by name, colours and appearance. Each glyph's
/// SVG gets its tint for `currentColor` and its surface for `--ri-bg`. In
/// the light appearance an isometric drawing's faces take the light
/// theme's opacities (`--ri-top` and `--ri-side` in ui/src/styles/tokens.css).
@MainActor
enum GlyphCache {
    private static var cache: [String: NSImage] = [:]

    static func image(_ name: String, color: UInt32, surface: UInt32, dark: Bool) -> NSImage? {
        let key = "\(name)|\(color)|\(surface)|\(dark)"
        if let img = cache[key] { return img }
        guard var svg = GlyphSVG.table[name] else { return nil }
        let hex = String(format: "#%06x", color)
        svg = svg.replacingOccurrences(of: "currentColor", with: hex)
        svg = svg.replacingOccurrences(of: #"var\(--ri-bg, #[0-9a-f]+\)"#, with: String(format: "#%06x", surface), options: .regularExpression)
        if !dark {
            svg = svg.replacingOccurrences(of: "fill-opacity=\"0.55\"", with: "fill-opacity=\"0.04\"")
                .replacingOccurrences(of: "fill-opacity=\"0.16\"", with: "fill-opacity=\"0.14\"")
        }
        svg = svg.replacingOccurrences(of: " vector-effect=\"non-scaling-stroke\"", with: "")
        guard let img = NSImage(data: Data(svg.utf8)) else { return nil }
        cache[key] = img
        return img
    }
}

/// Set by the shot harness: animated glyphs draw at rest, so a still image
/// never catches them mid-pulse.
private struct StillFrameKey: EnvironmentKey { static let defaultValue = false }

extension EnvironmentValues {
    /// Animated glyphs draw at rest, for a still image.
    var stillFrame: Bool {
        get { self[StillFrameKey.self] }
        set { self[StillFrameKey.self] = newValue }
    }
}

/// The live indicator, the Crescent in dots: three columns of afterimage
/// dots and the solid disc. The columns pulse in turn, as the UI's live
/// indicator does, unless the person asked for reduced motion. `scale`
/// draws it larger (the window's poster heads use 4). Without `disc` it's
/// the dots alone, what's left when nothing runs.
struct Trail: View {
    var color: Color = H.displacer
    var animated = true
    var scale: CGFloat = 1
    var disc = true
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.stillFrame) private var still

    /// (column, cx, cy, r) in the 19 by 12 box.
    private static let dots: [(Int, Double, Double, Double)] = [
        (0, 2, 4.3, 0.8), (0, 2, 7.7, 0.8),
        (1, 5.6, 2.7, 1), (1, 5.6, 6, 1.1), (1, 5.6, 9.3, 1),
        (2, 9.3, 3.8, 1.25), (2, 9.3, 8.2, 1.25),
    ]
    /// Resting opacity per column.
    private static let rest: [Double] = [0.45, 0.7, 1]

    var body: some View {
        let moving = animated && !reduceMotion && !still
        TimelineView(.animation(minimumInterval: 1 / 30, paused: !moving)) { ctx in
            Canvas { gc, size in
                let s = min(size.width / 19, size.height / 12)
                gc.scaleBy(x: s, y: s)
                let t = ctx.date.timeIntervalSinceReferenceDate
                for (col, cx, cy, r) in Self.dots {
                    let a = moving ? Self.pulse((t - Double(col) * 0.2) / 1.6) : Self.rest[col]
                    gc.fill(Path(ellipseIn: CGRect(x: cx - r, y: cy - r, width: 2 * r, height: 2 * r)), with: .color(color.opacity(a)))
                }
                if disc { gc.fill(Path(ellipseIn: CGRect(x: 15 - 3.7, y: 6 - 3.7, width: 7.4, height: 7.4)), with: .color(color)) }
            }
        }
        .frame(width: 19 * scale, height: 12 * scale)
        .accessibilityLabel(disc ? "live" : "stopped")
    }

    /// The lvd keyframes: 0% .2, 15% 1, 60% to 100% .2, eased out.
    private static func pulse(_ cycles: Double) -> Double {
        let x = cycles - cycles.rounded(.down)
        if x < 0.15 { return 0.2 + 0.8 * easeOut(x / 0.15) }
        if x < 0.6 { return 1 - 0.8 * easeOut((x - 0.15) / 0.45) }
        return 0.2
    }

    private static func easeOut(_ x: Double) -> Double { 1 - pow(1 - x, 2) }

    static func hex(cx: Double, cy: Double, r: Double) -> Path {
        var p = Path()
        for k in 0..<6 {
            let a = (60 * Double(k) - 90) * .pi / 180
            let pt = CGPoint(x: cx + r * cos(a), y: cy + r * sin(a))
            if k == 0 { p.move(to: pt) } else { p.addLine(to: pt) }
        }
        p.closeSubpath()
        return p
    }
}

/// A project's worktrees as hex cells, active ones filled (wtcells).
struct Cells: View {
    let active: Int
    let total: Int

    var body: some View {
        let n = min(total, 10)
        Canvas { gc, _ in
            for i in 0..<n {
                let cell = Trail.hex(cx: 5 + Double(i) * 8.6, cy: 6, r: 4.1)
                if i < active { gc.fill(cell, with: .color(H.wFill)) } else { gc.stroke(cell, with: .color(H.wMid), lineWidth: 1) }
            }
        }
        .frame(width: 10 + Double(max(n - 1, 0)) * 8.6, height: 12)
        .accessibilityLabel("\(active) of \(total) worktrees active")
    }
}
