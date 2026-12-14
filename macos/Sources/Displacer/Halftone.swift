import SwiftUI

/// The halftone disc the app draws as an accent: the Crescent's dots at
/// poster size, on rings, in the brand's six dot sizes.
enum Halftone {
    /// The six sizes, as fractions of the pitch.
    static let sizes: [Double] = [0.39, 0.34, 0.29, 0.25, 0.2, 0.15]

    /// One dot: its centre and radius, in rings.
    struct Dot { let x: Double; let y: Double; let r: Double }

    /// FNV-1a with its last bytes folded, as a number in [0, 1).
    static func fnv(_ s: String) -> Double {
        var h: UInt32 = 2166136261
        for u in s.utf16 { h ^= UInt32(u); h = h &* 16777619 }
        h ^= h >> 15; h = h &* 2246822519
        h ^= h >> 13; h = h &* 3266489917
        h ^= h >> 16
        return Double(h) / 4294967296
    }


    /// A whole halftone disc: dots on `rings` rings one unit apart, centred
    /// on the origin, spanning `rings + 0.5` units each way. Like the mark's
    /// dots they are largest on the right and step down evenly through the
    /// six sizes to the left, with nothing cut out and no ragged steps.
    static func disc(rings: Int) -> [Dot] {
        let span = Double(max(rings, 1))
        var out: [Dot] = [Dot(x: 0, y: 0, r: sizes[2])]
        for ring in 1...max(rings, 1) {
            let n = 6 * ring
            for i in 0..<n {
                let t = Double(i) * 2 * Double.pi / Double(n)
                let x = Double(ring) * cos(t), y = Double(ring) * sin(t)
                let j = min(5, max(0, Int(((span - x) / (2 * span) * 6).rounded(.down))))
                out.append(Dot(x: x, y: y, r: sizes[j]))
            }
        }
        return out
    }
}

/// An afterimage drawn `unit` points to a ring, centred on the view's
/// `centre` (in its own coordinates), in one colour.
struct Afterimage: View {
    let name: String
    var rings = 12
    var unit: CGFloat = 12
    let centre: CGPoint
    let color: Color

    var body: some View {
        let dots = Halftone.disc(rings: rings)
        Canvas { gc, _ in
            var p = Path()
            for d in dots {
                let r = d.r * unit
                p.addEllipse(in: CGRect(x: centre.x + d.x * unit - r, y: centre.y + d.y * unit - r, width: 2 * r, height: 2 * r))
            }
            gc.fill(p, with: .color(color))
        }
        .allowsHitTesting(false)
        .accessibilityHidden(true)
    }
}
