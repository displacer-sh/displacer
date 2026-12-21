import Foundation
import Testing
@testable import Displacer

@MainActor
@Suite("Starting the daemon")
struct StartStepsTests {
    private func starting(_ steps: [String]) -> DaemonModel {
        let m = DaemonModel()
        let now = Date()
        m.load(ModelFixture(startedAt: now, startSteps: Dictionary(uniqueKeysWithValues: steps.map { ($0, now) })))
        return m
    }

    @Test("a page loaded before the start doesn't hold the start open")
    func finishStart_pageAlreadyLoaded_ends() {
        let m = starting(["docker", "socket", "projects", "links"])
        m.setPageLoaded(true)
        #expect(m.startedAt == nil)
    }

    @Test("the start waits for a page that is still loading")
    func finishStart_pageLoading_waits() {
        let m = starting(["docker", "socket", "projects", "links"])
        m.setPageLoaded(false)
        m.finishStart()
        #expect(m.startedAt != nil)
        #expect(m.startSteps["web"] == nil)
    }

    @Test("a loaded page marks its step but waits for projects and links")
    func finishStart_linksPending_waits() {
        let m = starting(["docker", "socket"])
        m.setPageLoaded(true)
        #expect(m.startedAt != nil)
        #expect(m.startSteps["web"] != nil)
    }
}
