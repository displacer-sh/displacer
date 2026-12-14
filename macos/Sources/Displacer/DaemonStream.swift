import Foundation

/// The app's one stream from the daemon. DaemonModel holds
/// `GET /app/v1/stream` open while the daemon runs, acts on each message for
/// the panel, and hands each line as it came to its listeners (the window's
/// page, through AppEvents). A daemon without the stream answers 404; then
/// the model follows `/v1/events` as before, and listeners get nothing.
extension DaemonModel {
    private enum StreamEnd {
        /// The daemon answered 404: it predates the stream.
        case unsupported
        /// The stream ended or couldn't connect: the daemon went away.
        case ended
    }

    /// Follows the daemon until it goes away: its stream, or its events for
    /// an older daemon. The info is re-read every ten seconds meanwhile, as
    /// a backstop for changes no message names.
    func follow() async {
        let backstop = Task { [weak self] in
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(10))
                await self?.refresh()
            }
        }
        defer { backstop.cancel() }
        if await followStream() == .unsupported { await followEvents() }
    }

    /// Reads /app/v1/stream until it ends or the task is cancelled.
    private func followStream() async -> StreamEnd {
        let path = api.socketPath
        guard let conn = try? UnixHTTP.Connection(path: path, timeout: nil) else { return .ended }
        let end = await withTaskCancellationHandler {
            await Task.detached { [weak self] () -> StreamEnd in
                defer { conn.close() }
                do {
                    try UnixHTTP(socketPath: path).stream("/app/v1/stream", conn: conn) { line in
                        Task { @MainActor in self?.receivedLine(line) }
                        return true
                    }
                } catch UnixHTTP.Failure.status(404, _) {
                    return .unsupported
                } catch {}
                return .ended
            }.value
        } onCancel: {
            conn.close()
        }
        streaming = false
        return end
    }

    /// One line of the stream: to the listeners as it came, then acted on.
    /// An event is handled as /v1/events' were. A snapshot re-reads the
    /// instances whose status changed and what the daemon now judges. New
    /// stats are re-read while the panel shows them. The daemon judges
    /// Docker on this Mac from the stats, so a change in Docker's state
    /// there re-reads its judgments too.
    private func receivedLine(_ line: Data) {
        for deliver in listeners.values { deliver(line) }
        guard let m = try? JSONDecoder().decode(StreamMessage.self, from: line) else { return }
        streaming = true
        switch m.type {
        case "event":
            if let e = m.event { received(e) }
        case "snapshot":
            guard let ids = m.changed, !ids.isEmpty else { return }
            Task {
                await refreshJudgments()
                await refreshSummaries(only: Set(ids))
            }
        case "stats":
            guard panelOpen else { return }
            Task {
                await refreshStats()
                let judged = attention?.contains { $0.kind == "docker" } ?? false
                if (dockerError != nil) != judged { await refreshJudgments() }
            }
        default:
            break
        }
    }

    /// Hands each line of the stream to deliver, from now until `unlisten`.
    func listen(_ deliver: @escaping @MainActor (Data) -> Void) -> UUID {
        let id = UUID()
        listeners[id] = deliver
        return id
    }

    /// Stops handing lines to the listener `listen` returned `id` for.
    func unlisten(_ id: UUID) {
        listeners[id] = nil
    }
}
