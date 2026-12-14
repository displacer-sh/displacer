import AppKit
import SwiftUI

/// The app's palette for what it draws itself, matching the UI's tokens in
/// ui/src/styles/tokens.css. The menu bar panel is always dark, a popover
/// surface. The window's own screens follow the system's appearance, as the
/// UI does, through the adaptive colours, whose names start with `w`.
enum H {
    // MARK: The panel, a popover and the one lighter surface
    static let pop = Color(hex: 0x1d1f1e)
    static let popEdge = Color(hex: 0x323332)
    static let popHover = Color(hex: 0x2c2e2d)
    static let popPress = Color(hex: 0x3a3c3b)
    static let popRule = Color.white.opacity(0.09)
    static let popTrack = Color(hex: 0x333534)
    static let koFill = Color(hex: 0x271d1d)
    static let koHover = Color(hex: 0x332525)
    static let chip = Color(hex: 0x2a2c2b)
    static let chipEdge = Color(hex: 0x393a39)

    // MARK: Text and meaning, dark
    static let text = Color(hex: 0xedefee)
    static let text2 = Color(hex: 0xbcbdbc)
    static let displacer = Color(hex: 0xffa663)
    static let ok = Color(hex: 0x00ac44)
    static let bad = Color(hex: 0xe06060)
    static let fill = Color(hex: 0xd4d6d5)
    static let mid = Color(hex: 0x868887)
    static let edge3 = Color(hex: 0x7a7b7a)
    static let focus = Color(hex: 0xdadcda)
    static let btnPri = Color(hex: 0xedefee)
    static let btnPriText = Color(hex: 0x131413)

    // MARK: The window, adaptive, dark then light
    static let page = Color(dark: 0x0f100f, light: 0xf0f0f0)
    static let wText = Color(dark: 0xedefee, light: 0x222222)
    static let wText2 = Color(dark: 0xbcbdbc, light: 0x5a5a5a)
    static let wDisplacer = Color(dark: 0xffa663, light: 0x9e4b00)
    static let wDisplacerFill = Color(dark: 0xffa663, light: 0xb95e00)
    static let wBad = Color(dark: 0xe06060, light: 0x8c1733)
    static let wOk = Color(dark: 0x00ac44, light: 0x077045)
    static let wFill = Color(dark: 0xd4d6d5, light: 0x505050)
    static let wMid = Color(dark: 0x868887, light: 0x767676)
    /// A card's hairline, decorative only.
    static let wEdge = Color(dark: 0x202120, light: 0xdadada)
    /// Rules between rows, decorative only.
    static let wSep = Color(dark: 0x202120, light: 0xe4e4e4)
    /// Button edges, which carry meaning, so at least 3:1 contrast.
    static let wEdge3 = Color(dark: 0x7a7b7a, light: 0x747474)
    static let wBtn = Color(dark: 0x161716, light: 0xf8f8f8)
    static let wBtnHover = Color(dark: 0x1e1f1e, light: 0xe8e8e8)
    static let wPri = Color(dark: 0xedefee, light: 0x222222)
    static let wPriText = Color(dark: 0x131413, light: 0xf8f8f8)
    /// The log tail's background.
    static let wPanel = Color(dark: 0x141514, light: 0xf8f8f8)
    static let wKoEdge = Color(dark: 0x4a2828, light: 0xe0cdd2)
    static let wKoFill = Color(dark: 0x1a1212, light: 0xebe5e7)
    static let wFocus = Color(dark: 0xdadcda, light: 0x383838)

    /// The monospaced face for IDs, branches and figures.
    static let mono = Font.system(size: 12, design: .monospaced)
}

extension Color {
    /// A colour from a 0xrrggbb value in sRGB.
    init(hex: UInt32, opacity: Double = 1) {
        self.init(.sRGB, red: Double((hex >> 16) & 0xff) / 255, green: Double((hex >> 8) & 0xff) / 255,
                  blue: Double(hex & 0xff) / 255, opacity: opacity)
    }

    /// A colour that follows the view's appearance.
    init(dark: UInt32, light: UInt32) {
        self.init(nsColor: NSColor(name: nil) { ap in
            NSColor(hex: ap.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua ? dark : light)
        })
    }
}

extension NSColor {
    /// A colour from a 0xrrggbb value in sRGB.
    convenience init(hex: UInt32) {
        self.init(srgbRed: CGFloat((hex >> 16) & 0xff) / 255, green: CGFloat((hex >> 8) & 0xff) / 255,
                  blue: CGFloat(hex & 0xff) / 255, alpha: 1)
    }

    /// "#rrggbb", for colouring a glyph's SVG.
    var hexString: String {
        let c = usingColorSpace(.sRGB) ?? self
        return String(format: "#%02x%02x%02x", Int((c.redComponent * 255).rounded()),
                      Int((c.greenComponent * 255).rounded()), Int((c.blueComponent * 255).rounded()))
    }
}
