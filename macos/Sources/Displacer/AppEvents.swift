import Foundation
import WebKit

/// Hands the daemon's stream to the window's page while the new UI shows:
/// each line of `GET /app/v1/stream`, a JSON object with a `type`, goes to
/// `window.displacer.receive`. The stream is DaemonModel's, which holds it
/// for the menu panel too and reconnects it when the daemon comes back, so
/// the app holds one stream and the page never holds its own. A daemon
/// without the stream sends the page nothing. One per window.
@MainActor
final class AppEvents {
    private let model: DaemonModel
    private weak var webView: WKWebView?
    /// The window is open and listening, under this ID.
    private var listener: UUID?

    init(model: DaemonModel) {
        self.model = model
    }

    /// Starts handing lines to webView, unless already doing so.
    func start(_ webView: WKWebView) {
        self.webView = webView
        guard listener == nil else { return }
        listener = model.listen { [weak self] line in self?.deliver(line) }
    }

    /// Stops: the window closed, or the old UI is showing.
    func stop() {
        if let listener { model.unlisten(listener) }
        listener = nil
    }

    private func deliver(_ line: Data) {
        guard listener != nil, let webView,
              let m = (try? JSONSerialization.jsonObject(with: line)) as? [String: Any], m["type"] != nil
        else { return }
        webView.callAsyncJavaScript("window.displacer && window.displacer.receive(m)",
                                    arguments: ["m": m], in: nil, in: .page, completionHandler: nil)
    }
}
