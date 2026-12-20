import Foundation
import Testing
@testable import Displacer

private func decode<T: Decodable>(_ type: T.Type, _ json: String) throws -> T {
    try JSONDecoder().decode(type, from: Data(json.utf8))
}

@Suite("Daemon answers")
struct DecodingTests {
    @Test("an instance's status reduces to the menu's counts")
    func instanceSummary_status_counts() throws {
        let s = try decode(InstanceSummary.self, """
            {"services": [
              {"service": "api", "state": "running", "forked": true},
              {"service": "migrate", "state": "done"},
              {"service": "db", "state": "running", "shared": "pg"},
              {"service": "cache", "state": "running", "shared": "pg", "team": "acme"},
              {"service": "search", "state": "stopped", "own": true, "away": "devbox"}
            ],
            "suggestions": {"fork": {"api": "changed"}, "redeploy": {"web": "changed", "worker": "changed"}},
            "ownBase": true}
            """)
        #expect(s.up == 4)
        #expect(s.forks == 1)
        #expect(s.suggestions == 3)
        #expect(s.shared == ["db"])
        #expect(s.own == ["search"])
        #expect(s.away == 1)
        #expect(s.ownBase)
        #expect(s.team == nil)
    }

    @Test("an empty status has nothing up")
    func instanceSummary_empty_zero() throws {
        let s = try decode(InstanceSummary.self, "{}")
        #expect(s.up == 0 && s.forks == 0 && s.suggestions == 0 && s.away == 0)
        #expect(!s.ownBase)
    }

    @Test("a team's title is the person's name working solo, else the team's", arguments: [
        (#"{"name":"Personal","identity":"alice@example.com","people":1}"#, "alice"),
        (#"{"name":"Personal","identity":"alice@example.com","people":1,"personal":true}"#, "alice"),
        (#"{"name":"acme","identity":"alice@example.com","people":1,"personal":false}"#, "acme"),
        (#"{"name":"Personal","person":"alice","people":1}"#, "alice"),
        (#"{"name":"acme","identity":"alice@example.com","people":6}"#, "acme"),
        (#"{"people":6}"#, "displacer"),
    ])
    func teamSummary_title_matchesTable(json: String, want: String) throws {
        #expect(try decode(TeamSummary.self, json).title == want)
    }

    @Test("the hub is the agent named with a (hub) suffix")
    func daemonInfo_hub_splitFromMachines() throws {
        let info = try decode(DaemonInfo.self, """
            {"node": "laptop", "pid": 1, "projects": [], "agents": [
              {"name": "devbox", "addr": "devbox:7443", "connected": true},
              {"name": "pg", "addr": "hub:pg", "connected": false, "connecting": true},
              {"name": "hub (hub)", "addr": "hub.example.com:7600", "connected": true}
            ]}
            """)
        #expect(info.machines.map(\.name) == ["devbox", "pg"])
        #expect(info.hub?.name == "hub (hub)")
        #expect(info.machines[1].isConnecting)
        #expect(!info.machines[1].isDown)
    }
}

@Suite("What the panel shows")
@MainActor
struct PanelDataTests {
    @Test("a reason is cut at its first semicolon or line, and to 64 characters", arguments: [
        ("no route to host", "no route to host"),
        ("no route to host; retrying", "no route to host"),
        ("first line\nsecond", "first line"),
        (String(repeating: "x", count: 70), String(repeating: "x", count: 63) + "…"),
    ])
    func firstClause_reason_matchesTable(reason: String, want: String) {
        #expect(DaemonModel.firstClause(reason) == want)
    }

    @Test("the status icon follows the daemon's overall state", arguments: [
        (false, nil, false, StatusIcon.down),
        (true, nil, false, .idle),
        (true, nil, true, .live),
        (true, "idle", false, .idle),
        (true, "live", false, .live),
        (true, "problem", true, .problem),
    ] as [(Bool, String?, Bool, StatusIcon)])
    func statusIcon_state_matchesTable(running: Bool, state: String?, syncing: Bool, want: StatusIcon) throws {
        let live = try state.map { try decode(LiveState.self, #"{"state":"\#($0)","work":[],"problems":0}"#) }
        #expect(DaemonModel.statusIcon(running: running, live: live, syncing: syncing) == want)
    }

    @Test("an RFC 3339 time parses with or without fractions", arguments: [
        "2026-12-12T14:12:04Z",
        "2026-12-12T14:12:04.000Z",
        "2026-12-12T09:12:04-05:00",
    ])
    func date_rfc3339_parsed(s: String) {
        #expect(DaemonModel.date(s) == Date(timeIntervalSince1970: 1_797_084_724))
    }
}

@Suite("Reachability")
@MainActor
struct ReachabilityTests {
    @Test("two builds differ by their commit, else by the text before the date", arguments: [
        ("0.9.4 (a1c3f2e, 2026-12-12T10:00:00Z)", "a1c3f2e"),
        ("displacer 0.9.4 (a1c3f2e, 2026-12-12)", "a1c3f2e"),
        ("0.9.4 (a1c3f2e)", "a1c3f2e"),
        ("dev, 2026-12-12", "dev"),
        ("0.9.4", "0.9.4"),
    ])
    func build_version_matchesTable(version: String, want: String) {
        #expect(Reachability.build(version) == want)
    }

    @Test("the short version drops the commit and date")
    func short_version_number() {
        #expect(BinaryVersion.short("0.9.4 (a1c3f2e, 2026-12-12)") == "0.9.4")
    }
}
