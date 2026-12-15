import Foundation
@preconcurrency import Sparkle

/// Sparkle's user driver with no windows of its own: each step goes to
/// ``AppUpdater``, which the app's UI shows. A person already chose to
/// update, so an update found is installed without asking again. Sparkle
/// calls these on the main thread.
final class UpdateDriver: NSObject, SPUUserDriver, @unchecked Sendable {
    private weak var owner: AppUpdater?
    init(owner: AppUpdater) { self.owner = owner }

    private func on(_ f: @MainActor (AppUpdater) -> Void) {
        MainActor.assumeIsolated { if let owner { f(owner) } }
    }

    func show(_ request: SPUUpdatePermissionRequest, reply: @escaping (SUUpdatePermissionResponse) -> Void) {
        reply(SUUpdatePermissionResponse(automaticUpdateChecks: false, sendSystemProfile: false))
    }

    func showUserInitiatedUpdateCheck(cancellation: @escaping () -> Void) {}

    func showUpdateFound(with appcastItem: SUAppcastItem, state: SPUUserUpdateState, reply: @escaping (SPUUserUpdateChoice) -> Void) {
        reply(.install)
    }

    func showUpdateReleaseNotes(with downloadData: SPUDownloadData) {}
    func showUpdateReleaseNotesFailedToDownloadWithError(_ error: any Error) {}

    func showUpdateNotFoundWithError(_ error: any Error, acknowledgement: @escaping () -> Void) {
        on { $0.fail("No newer version was found.") }
        acknowledgement()
    }

    func showUpdaterError(_ error: any Error, acknowledgement: @escaping () -> Void) {
        on { $0.fail(error.localizedDescription) }
        acknowledgement()
    }

    func showDownloadInitiated(cancellation: @escaping () -> Void) { on { $0.downloadStarted() } }
    func showDownloadDidReceiveExpectedContentLength(_ expectedContentLength: UInt64) { on { $0.expect(expectedContentLength) } }
    func showDownloadDidReceiveData(ofLength length: UInt64) { on { $0.receive(length) } }
    func showDownloadDidStartExtractingUpdate() { on { $0.set(.extracting) } }
    func showExtractionReceivedProgress(_ progress: Double) { on { $0.set(.extracting, progress: progress) } }

    func showReady(toInstallAndRelaunch reply: @escaping (SPUUserUpdateChoice) -> Void) {
        on { $0.ready(reply) }
    }

    func showInstallingUpdate(withApplicationTerminated applicationTerminated: Bool, retryTerminatingApplication: @escaping () -> Void) {
        on { $0.set(.installing) }
    }

    func showUpdateInstalledAndRelaunched(_ relaunched: Bool, acknowledgement: @escaping () -> Void) {
        acknowledgement()
    }

    func showUpdateInFocus() {}

    func dismissUpdateInstallation() { on { $0.done() } }
}
