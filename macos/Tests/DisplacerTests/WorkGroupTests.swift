import Foundation
import Testing
@testable import Displacer

@Suite("The panel's working row")
struct WorkGroupTests {
    private func agents(_ json: String) throws -> [DaemonInfo.CodingAgent] {
        try JSONDecoder().decode([DaemonInfo.CodingAgent].self, from: Data(json.utf8))
    }

    private func projects(_ json: String) throws -> [DaemonInfo.Project] {
        try JSONDecoder().decode([DaemonInfo.Project].self, from: Data(json.utf8))
    }

    @Test("agents sharing a checkout fold into one entry with a count and what they asked for")
    func workLine_sharedCheckout_folds() throws {
        let ps = try projects("""
        [{"name":"displacer","project":"displacer","instance":"base","branch":"main","dir":"/d","state":"running"},
         {"name":"displacer.feat-x","project":"displacer","instance":"feat-x","branch":"feat/x","dir":"/w","state":"running"}]
        """)
        let base = try agents("""
        [{"id":1,"client":"claude-code","dir":"/d","instance":"displacer"},
         {"id":2,"client":"claude-code","dir":"/d","instance":"displacer","doing":"editing api"},
         {"id":3,"client":"claude-code","dir":"/d","instance":"displacer"}]
        """)
        let gs = WorkLines.workGroups(base, projects: ps)
        #expect(gs.count == 1)
        #expect(WorkLines.workLine(gs) == "displacer ×3 · editing api")

        let both = try base + agents("""
        [{"id":4,"client":"cursor","dir":"/w","instance":"displacer.feat-x"}]
        """)
        #expect(WorkLines.workLine(WorkLines.workGroups(both, projects: ps)) == "displacer ×3 · displacer feat/x")
    }
}
