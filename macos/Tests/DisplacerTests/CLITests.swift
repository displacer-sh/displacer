import Foundation
import Testing
@testable import Displacer

@Suite("CLI")
struct CLITests {
    @Test("output larger than a pipe holds comes back whole", .timeLimit(.minutes(1)))
    func run_largeOutput_returnsAll() async throws {
        // 256 KiB: a pipe holds 64 KiB, so a reader that waits for the
        // process to exit never sees it exit.
        let out = try await CLI.run(URL(fileURLWithPath: "/bin/sh"),
                                    ["-c", "head -c 262144 /dev/zero | tr '\\0' a"])
        #expect(out.count == 262_144)
    }

    @Test("a failing command throws its output")
    func run_failure_throwsOutput() async {
        await #expect(throws: CLI.Failure.self) {
            _ = try await CLI.run(URL(fileURLWithPath: "/bin/sh"), ["-c", "echo nope; exit 3"])
        }
    }
}
