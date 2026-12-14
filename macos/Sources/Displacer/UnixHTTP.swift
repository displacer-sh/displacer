import Darwin
import Foundation

/// A minimal HTTP/1.1 client over a unix socket, for the daemon's control
/// API (`<config dir>/ctl.sock`). URLSession can't dial unix sockets, and the
/// API is small: JSON requests, plus one newline-delimited JSON stream.
/// Every call blocks; run it off the main thread.
struct UnixHTTP {
    let socketPath: String

    /// A whole response.
    struct Response {
        let status: Int
        let body: Data
        /// The response's headers, by lowercased name.
        var headers: [String: String] = [:]
    }

    /// Why a request failed: no connection, a reply that isn't HTTP, or a
    /// status other than 200 with the daemon's message.
    enum Failure: Error, LocalizedError {
        case connect(String)
        case protocolError(String)
        case status(Int, String)

        var errorDescription: String? {
            switch self {
            case .connect(let m): return m
            case .protocolError(let m): return "bad response from the daemon: \(m)"
            case .status(let code, let m): return m.isEmpty ? "the daemon answered \(code)" : m
            }
        }
    }

    /// Sends one request and reads the whole response.
    func request(_ method: String, _ path: String, body: Data? = nil, timeout: TimeInterval = 5) throws -> Response {
        let conn = try Connection(path: socketPath, timeout: timeout)
        defer { conn.close() }
        try conn.send(method: method, path: path, body: body)
        let (status, headers) = try conn.readHead()
        var body = Data()
        try conn.readBody(headers: headers) { body.append($0); return true }
        return Response(status: status, body: body, headers: headers)
    }

    /// Decodes a 200 response's JSON, or throws the daemon's `{"error": …}`.
    func json<T: Decodable>(_ type: T.Type, _ method: String, _ path: String, body: Data? = nil, timeout: TimeInterval = 15) throws -> T {
        let r = try request(method, path, body: body, timeout: timeout)
        guard r.status == 200 else {
            let msg = (try? JSONDecoder().decode([String: String].self, from: r.body))?["error"]
                ?? String(decoding: r.body, as: UTF8.self).trimmingCharacters(in: .whitespacesAndNewlines)
            throw Failure.status(r.status, msg)
        }
        return try JSONDecoder().decode(T.self, from: r.body)
    }

    /// Opens a streaming GET whose body is newline-delimited. `onLine` runs
    /// on the calling thread for each line until the stream ends, it
    /// returns false, or `conn.close()` is called from elsewhere.
    func stream(_ path: String, conn: Connection, onLine: (Data) -> Bool) throws {
        try conn.send(method: "GET", path: path)
        let (status, headers) = try conn.readHead()
        guard status == 200 else { throw Failure.status(status, "") }
        var pending = Data()
        try conn.readBody(headers: headers) { chunk in
            pending.append(chunk)
            while let nl = pending.firstIndex(of: 0x0A) {
                let line = pending[pending.startIndex..<nl]
                pending = Data(pending[(nl + 1)...])
                if !line.isEmpty, !onLine(Data(line)) { return false }
            }
            return true
        }
    }

    /// One socket. `close` may be called from another thread to end a
    /// blocking read.
    ///
    /// It's `@unchecked Sendable` so a task can close it while another
    /// thread reads from it. Only `close` is safe across threads, and a lock
    /// guards it. Every other call belongs to the one thread that sends
    /// and reads.
    final class Connection: @unchecked Sendable {
        private let fd: Int32
        private var buf = Data()
        private let lock = NSLock()
        private var closed = false

        init(path: String, timeout: TimeInterval?) throws {
            fd = socket(AF_UNIX, SOCK_STREAM, 0)
            guard fd >= 0 else { throw Failure.connect("socket: \(String(cString: strerror(errno)))") }
            var on: Int32 = 1
            setsockopt(fd, SOL_SOCKET, SO_NOSIGPIPE, &on, socklen_t(MemoryLayout<Int32>.size))
            if let timeout {
                var tv = timeval(tv_sec: Int(timeout), tv_usec: 0)
                setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &tv, socklen_t(MemoryLayout<timeval>.size))
                setsockopt(fd, SOL_SOCKET, SO_SNDTIMEO, &tv, socklen_t(MemoryLayout<timeval>.size))
            }
            var addr = sockaddr_un()
            addr.sun_family = sa_family_t(AF_UNIX)
            let bytes = Array(path.utf8)
            let cap = MemoryLayout.size(ofValue: addr.sun_path)
            guard bytes.count < cap else {
                Darwin.close(fd)
                throw Failure.connect("socket path too long: \(path)")
            }
            withUnsafeMutableBytes(of: &addr.sun_path) { raw in
                raw.copyBytes(from: bytes)
                raw[bytes.count] = 0
            }
            let rc = withUnsafePointer(to: &addr) {
                $0.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                    Darwin.connect(fd, $0, socklen_t(MemoryLayout<sockaddr_un>.size))
                }
            }
            guard rc == 0 else {
                let msg = String(cString: strerror(errno))
                Darwin.close(fd)
                throw Failure.connect("connect \(path): \(msg)")
            }
        }

        /// Shuts the socket down and closes it, once.
        func close() {
            lock.lock()
            defer { lock.unlock() }
            guard !closed else { return }
            closed = true
            shutdown(fd, SHUT_RDWR)
            Darwin.close(fd)
        }

        /// Writes a request with `Connection: close`, and a JSON body if given.
        func send(method: String, path: String, body: Data? = nil) throws {
            var head = "\(method) \(path) HTTP/1.1\r\nHost: displacer\r\nConnection: close\r\n"
            if body != nil { head += "Content-Type: application/json\r\n" }
            head += "Content-Length: \(body?.count ?? 0)\r\n\r\n"
            let data = Array(head.utf8) + Array(body ?? Data())
            var off = 0
            while off < data.count {
                let n = data.withUnsafeBytes { Darwin.write(fd, $0.baseAddress! + off, data.count - off) }
                guard n > 0 else { throw Failure.connect("write: \(String(cString: strerror(errno)))") }
                off += n
            }
        }

        /// Reads more bytes into the buffer; false at end of stream.
        private func fill() throws -> Bool {
            var tmp = [UInt8](repeating: 0, count: 16 * 1024)
            let n = tmp.withUnsafeMutableBytes { Darwin.read(fd, $0.baseAddress!, $0.count) }
            if n < 0 { throw Failure.connect("read: \(String(cString: strerror(errno)))") }
            if n == 0 { return false }
            buf.append(contentsOf: tmp[0..<n])
            return true
        }

        private func readLine() throws -> String {
            while true {
                if let r = buf.range(of: Data([0x0D, 0x0A])) {
                    let line = String(decoding: buf[buf.startIndex..<r.lowerBound], as: UTF8.self)
                    buf = Data(buf[r.upperBound...])
                    return line
                }
                guard try fill() else { throw Failure.protocolError("connection closed mid-line") }
            }
        }

        private func readExact(_ n: Int) throws -> Data {
            while buf.count < n {
                guard try fill() else { throw Failure.protocolError("connection closed mid-body") }
            }
            let out = Data(buf.prefix(n))
            buf = Data(buf.dropFirst(n))
            return out
        }

        /// Reads the status line and headers: the status, and the headers
        /// by lowercased name.
        func readHead() throws -> (Int, [String: String]) {
            let statusLine = try readLine()
            let parts = statusLine.split(separator: " ", maxSplits: 2)
            guard parts.count >= 2, let status = Int(parts[1]) else {
                throw Failure.protocolError(statusLine)
            }
            var headers: [String: String] = [:]
            while true {
                let line = try readLine()
                if line.isEmpty { break }
                if let colon = line.firstIndex(of: ":") {
                    let k = line[..<colon].lowercased()
                    headers[k] = line[line.index(after: colon)...].trimmingCharacters(in: .whitespaces)
                }
            }
            return (status, headers)
        }

        /// Hands the body to `chunk` piece by piece (chunked, sized, or to
        /// EOF) until it ends or `chunk` returns false.
        func readBody(headers: [String: String], chunk: (Data) -> Bool) throws {
            if headers["transfer-encoding"]?.lowercased() == "chunked" {
                while true {
                    let sizeLine = try readLine()
                    let hex = sizeLine.split(separator: ";").first.map(String.init) ?? ""
                    guard let size = Int(hex.trimmingCharacters(in: .whitespaces), radix: 16) else {
                        throw Failure.protocolError("chunk size \(sizeLine)")
                    }
                    if size == 0 { return }
                    let data = try readExact(size)
                    _ = try readLine()
                    if !chunk(data) { return }
                }
            }
            if let len = headers["content-length"].flatMap(Int.init) {
                _ = chunk(try readExact(len))
                return
            }
            if !buf.isEmpty, !chunk(buf) { return }
            buf.removeAll()
            while try fill() {
                let data = buf
                buf.removeAll()
                if !chunk(data) { return }
            }
        }
    }
}
