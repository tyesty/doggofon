import Foundation
import WatchConnectivity

/// Hands the sign-in to the Apple Watch, which then talks to the server by itself, also without
/// the iPhone nearby.
@MainActor
final class WatchLink: NSObject {
    static let shared = WatchLink()

    func start() {
        guard WCSession.isSupported() else { return }
        WCSession.default.delegate = self
        WCSession.default.activate()
    }

    /// Sends the current sign-in, or that there is none.
    func send() {
        guard WCSession.isSupported(), WCSession.default.activationState == .activated, WCSession.default.isWatchAppInstalled else { return }
        let c = Model.shared.credentials
        try? WCSession.default.updateApplicationContext(c.map { ["server": $0.server.absoluteString, "token": $0.token] } ?? ["signedOut": true])
    }
}

extension WatchLink: WCSessionDelegate {
    nonisolated func session(_ session: WCSession, activationDidCompleteWith state: WCSessionActivationState, error: Error?) {
        Task { @MainActor in self.send() }
    }

    nonisolated func sessionWatchStateDidChange(_ session: WCSession) {
        Task { @MainActor in self.send() }
    }

    nonisolated func sessionDidBecomeInactive(_ session: WCSession) {}

    /// Somebody switched to another watch.
    nonisolated func sessionDidDeactivate(_ session: WCSession) { session.activate() }
}
