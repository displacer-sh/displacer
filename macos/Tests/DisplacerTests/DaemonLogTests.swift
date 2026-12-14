import Foundation
import Testing
@testable import Displacer

@Suite("DaemonLog")
struct DaemonLogTests {
    static let clean = """
        time=2026-12-12T09:12:04.000-05:00 level=INFO msg="displacer daemon starting" version="0.9.4 (a1c3f2e, 2026-12-12)"
        time=2026-12-12T09:41:02.000-05:00 level=INFO msg="daemon stopping"
        """

    static let crashed = """
        time=2026-12-12T09:00:00.000-05:00 level=INFO msg="displacer daemon starting" version="0.9.3 (0000000, 2026-12-11)"
        time=2026-12-12T09:05:00.000-05:00 level=INFO msg="daemon stopping"
        time=2026-12-12T10:55:02.000-05:00 level=INFO msg="displacer daemon starting" version="0.9.4 (a1c3f2e, 2026-12-12)"
        time=2026-12-12T14:07:33.000-05:00 level=INFO msg="link lost" peer=devbox
        panic: runtime error: invalid memory address or nil pointer dereference
        [signal SIGSEGV: segmentation violation code=0x2 addr=0x40 pc=0x1029c4f10]
        goroutine 418 [running]:
        example.com/displacer/internal/mesh.(*Link).upgrade(0x0, {0x103a1e2c8, 0x14000a2c0f0})
                /home/alice/src/displacer/internal/mesh/link.go:212 +0x40
        """

    @Test("a run that logged stopping is finished")
    func parse_cleanStop_finished() {
        let log = DaemonLog.parse(Self.clean)
        #expect(log.version == "0.9.4 (a1c3f2e, 2026-12-12)")
        #expect(log.startedAt != nil)
        #expect(log.stoppedAt != nil)
        #expect(!log.unfinished)
        #expect(log.error == nil)
        #expect(log.tail.count == 2)
    }

    @Test("a panic after the last start is the error, and its first frame is where")
    func parse_panic_errorAndWhere() {
        let log = DaemonLog.parse(Self.crashed)
        #expect(log.version == "0.9.4 (a1c3f2e, 2026-12-12)")
        #expect(log.unfinished)
        #expect(log.error == "panic: runtime error: invalid memory address or nil pointer dereference")
        #expect(log.errorWhere == "mesh.(*Link).upgrade  internal/mesh/link.go:212")
        #expect(log.tail.count == 6)
    }

    @Test("a log with no start says nothing about a run")
    func parse_noStart_empty() {
        let log = DaemonLog.parse("time=2026-12-12T09:00:00Z level=INFO msg=\"something else\"\n")
        #expect(log.startedAt == nil)
        #expect(log.version == nil)
        #expect(!log.unfinished)
        #expect(log.tail.count == 1)
    }

    @Test("reads a field from slog text or JSON", arguments: [
        (#"time=x msg="hi" version="0.9.4 (a1c3f2e)" node=devbox"#, "version", "0.9.4 (a1c3f2e)"),
        (#"time=x msg="hi" node=devbox pid=7"#, "node", "devbox"),
        (#"{"time":"x","version":"0.9.4"}"#, "version", "0.9.4"),
        (#"time=x msg="hi""#, "version", nil),
    ] as [(String, String, String?)])
    func field_line_matchesTable(line: String, key: String, want: String?) {
        #expect(DaemonLog.field(line, key) == want)
    }

    @Test("reads RFC 3339 times with or without fractions", arguments: [
        "time=2026-12-12T09:12:04.000-05:00 msg=x",
        "time=2026-12-12T09:12:04-05:00 msg=x",
        #"{"time":"2026-12-12T14:12:04Z"}"#,
    ])
    func time_line_parsed(line: String) {
        #expect(DaemonLog.time(line) == Date(timeIntervalSince1970: 1_797_084_724))
    }
}
