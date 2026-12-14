// Renders the app icon, the Crescent (tangerine dots, a light disc) on the
// app's dark grey tile, into an .iconset for iconutil:
//
//   macos/icon/make-icon.sh   (writes macos/AppIcon.icns)
//
// The tile follows Apple's icon grid: an 824-point rounded square on a
// 1024 canvas, with a soft shadow, a top-to-bottom gradient and a light rim.
import AppKit
import SwiftUI

/// A colour from a 0xRRGGBB value in sRGB, with alpha `a`.
func rgb(_ hex: UInt32, _ a: CGFloat = 1) -> CGColor {
    NSColor(srgbRed: CGFloat((hex >> 16) & 0xFF) / 255, green: CGFloat((hex >> 8) & 0xFF) / 255,
            blue: CGFloat(hex & 0xFF) / 255, alpha: a).cgColor
}

/// Draws the icon `px` pixels square and returns it as PNG.
///
/// The tile has a soft drop shadow, then a gradient from the sidebar's grey
/// at the top to the content's near-black at the bottom, and a thin light
/// rim along its top edge, as macOS icons have. The mark sits centred in
/// the tile: the tangerine dots, then the light disc over them, each with a
/// dark shadow beneath.
@MainActor
func render(_ px: Int) -> Data {
    let rep = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: px, pixelsHigh: px, bitsPerSample: 8,
                               samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
                               colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)!
    NSGraphicsContext.saveGraphicsState()
    let gc = NSGraphicsContext(bitmapImageRep: rep)!
    NSGraphicsContext.current = gc
    let ctx = gc.cgContext
    let s = CGFloat(px) / 1024
    ctx.scaleBy(x: s, y: s)
    ctx.translateBy(x: 0, y: 1024)
    ctx.scaleBy(x: 1, y: -1)
    let tile = CGRect(x: 100, y: 100, width: 824, height: 824)
    let shape = CGPath(roundedRect: tile, cornerWidth: 185, cornerHeight: 185, transform: nil)

    ctx.saveGState()
    ctx.setShadow(offset: CGSize(width: 0, height: 10), blur: 24, color: rgb(0x000000, 0.35))
    ctx.setFillColor(rgb(0x1A1B1A))
    ctx.addPath(shape)
    ctx.fillPath()
    ctx.restoreGState()
    let (top, bottom): (UInt32, UInt32) = (0x2A2B2A, 0x121312)
    ctx.saveGState()
    ctx.addPath(shape)
    ctx.clip()
    let grad = CGGradient(colorsSpace: CGColorSpace(name: CGColorSpace.sRGB), colors: [rgb(top), rgb(bottom)] as CFArray, locations: [0, 1])!
    ctx.drawLinearGradient(grad, start: CGPoint(x: 512, y: 100), end: CGPoint(x: 512, y: 924), options: [])
    ctx.setStrokeColor(rgb(0xFFFFFF, 0.12))
    ctx.setLineWidth(6)
    ctx.addPath(CGPath(roundedRect: tile.insetBy(dx: 3, dy: 3), cornerWidth: 182, cornerHeight: 182, transform: nil))
    ctx.strokePath()
    ctx.restoreGState()

    let box = tile.insetBy(dx: 120, dy: 170)
    for (part, color) in [(CrescentMark.Part.dots, rgb(0xFFA663)), (.disc, rgb(0xEDEFEE))] {
        ctx.saveGState()
        ctx.setShadow(offset: CGSize(width: 0, height: 10), blur: 18, color: rgb(0x000000, 0.45))
        ctx.setFillColor(color)
        ctx.addPath(CrescentMark(part: part).path(in: box).cgPath)
        ctx.fillPath()
        ctx.restoreGState()
    }
    NSGraphicsContext.restoreGraphicsState()
    return rep.representation(using: .png, properties: [:])!
}

MainActor.assumeIsolated {
    let dir = URL(fileURLWithPath: CommandLine.arguments[1])
    for (pt, scales) in [(16, [1, 2]), (32, [1, 2]), (128, [1, 2]), (256, [1, 2]), (512, [1, 2])] {
        for sc in scales {
            let name = sc == 1 ? "icon_\(pt)x\(pt).png" : "icon_\(pt)x\(pt)@2x.png"
            try! render(pt * sc).write(to: dir.appendingPathComponent(name))
        }
    }
}
