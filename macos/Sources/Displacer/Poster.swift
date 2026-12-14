import CoreText
import Foundation
import SwiftUI

/// The poster voice: Big Shoulders Display at weight 800, uppercase. The
/// face ships in the app's resource bundle and is registered for this
/// process the first time a poster line is drawn. When it can't be found or
/// registered, lines fall back to the system's heavy face.
enum Poster {
    /// The face's file in the resource bundle's Fonts folder.
    static let file = "big-shoulders-display-latin-800-normal.woff2"

    /// The face's PostScript name once registered, nil when it couldn't be.
    static let name: String? = register()

    /// The poster face at `size` points, or the system's heavy face.
    static func font(size: CGFloat) -> Font {
        guard let name else { return .system(size: size, weight: .heavy) }
        return .custom(name, fixedSize: size)
    }

    /// Registers the face (process scope) and returns its PostScript name.
    /// A face already registered, by an earlier call or a second copy, is
    /// fine. Any other failure leaves the fallback.
    private static func register() -> String? {
        guard let url = fontURL() else { return nil }
        var err: Unmanaged<CFError>?
        if !CTFontManagerRegisterFontsForURL(url as CFURL, .process, &err) {
            let e = err?.takeRetainedValue()
            if let e, CFErrorGetCode(e) != CTFontManagerError.alreadyRegistered.rawValue { return nil }
        }
        guard let ds = CTFontManagerCreateFontDescriptorsFromURL(url as CFURL) as? [CTFontDescriptor],
              let d = ds.first else { return nil }
        return CTFontDescriptorCopyAttribute(d, kCTFontNameAttribute) as? String
    }

    /// SwiftPM's resource bundle: in Contents/Resources of the app (build.sh
    /// puts it there), or beside the executable of a `swift build`. Looked
    /// up by hand, since Bundle.module traps when the bundle isn't found.
    private static func fontURL() -> URL? {
        let bundle = "Displacer_Displacer.bundle"
        let exe = Bundle.main.executableURL?.deletingLastPathComponent()
        let roots = [Bundle.main.resourceURL, Bundle.main.bundleURL, exe].compactMap { $0 }
        for root in roots {
            for sub in ["Fonts/" + file, "Contents/Resources/Fonts/" + file] {
                let u = root.appendingPathComponent(bundle).appendingPathComponent(sub)
                if FileManager.default.fileExists(atPath: u.path) { return u }
            }
        }
        return nil
    }
}

/// A poster line: one line, uppercase, at `size` points, shrinking to fit
/// a narrow window rather than wrapping. It shrinks only to the width: a
/// short window scrolls instead.
struct PosterLine: View {
    let text: String
    var size: CGFloat = 64

    var body: some View {
        Text(text)
            .font(Poster.font(size: size))
            .textCase(.uppercase)
            .lineLimit(1)
            .minimumScaleFactor(0.5)
            .fixedSize(horizontal: false, vertical: true)
            .accessibilityAddTraits(.isHeader)
    }
}
