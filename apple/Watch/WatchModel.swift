import SwiftUI
import WatchConnectivity
import WidgetKit

/// The sign-in, taken over from the iPhone, and what Doggofon sees now.
@MainActor @Observable
final class WatchModel: NSObject {
    static let shared = WatchModel()

    private(set) var credentials = WatchModel.testCredentials ?? Keychain.load()
    private(set) var state: LiveState?
    private(set) var offline = false
    /// The camera somebody chose; without one Doggofon chooses.
    var pick: String?
    /// Whether the video is open.
    var live = false

    var api: API? { credentials.map(API.init) }
    var cameras: [Camera] { state?.here ?? [] }
    /// What the large picture shows.
    var camera: Camera? { state?.shown(pick) }
    /// Those that can show something, to go through them.
    private var showing: [Camera] { cameras.filter(\.picture) }
    var several: Bool { showing.count > 1 }

    @ObservationIgnored private var listener: Task<Void, Never>?

    private static var testCredentials: Credentials? {
        #if DEBUG
        let env = ProcessInfo.processInfo.environment
        if let url = env["DOGGOFON_TEST_SERVER"].flatMap(URL.init), let token = env["DOGGOFON_TEST_TOKEN"] {
            // Kept, because the watch face and notifications run without these variables.
            let c = Credentials(server: url, token: token)
            Keychain.save(c)
            return c
        }
        #endif
        return nil
    }

    func start() {
        guard WCSession.isSupported() else { return }
        WCSession.default.delegate = self
        WCSession.default.activate()
    }

    func next() {
        guard let now = showing.firstIndex(where: { $0.id == camera?.id }) else { return }
        pick = showing[(now + 1) % showing.count].id
    }

    /// Opens the video of a camera, however far the app is.
    func watch(_ camera: String) {
        pick = camera
        live = true
    }

    func refreshFace() { WidgetCenter.shared.reloadAllTimelines() }

    private func show(_ s: LiveState) {
        // The watch face takes over at once what somebody sees here.
        if s.session?.id != state?.session?.id || s.mood.text != state?.mood.text { refreshFace() }
        state = s
    }

    func connect() {
        guard let api, listener == nil else { return }
        listener = Task {
            var since = Date.now
            while !Task.isCancelled {
                do {
                    for try await s in api.live() { Texts.dog = s.dog; show(s); offline = false; since = .now }
                } catch let e as DoggofonError where e.code == "login_required" {
                    take(nil)
                    return
                } catch {}
                if Task.isCancelled { return }
                if Date.now.timeIntervalSince(since) > 10 { state = nil; offline = true }
                try? await Task.sleep(for: .seconds(1))
            }
        }
    }

    func disconnect() {
        listener?.cancel()
        listener = nil
    }

    private func take(_ c: Credentials?) {
        guard c != credentials else { return }
        disconnect()
        state = nil
        offline = false
        credentials = c
        if let c { Keychain.save(c); connect() } else { Keychain.clear() }
        refreshFace()
    }

    fileprivate func received(server: String?, token: String?, signedOut: Bool) {
        if let url = server.flatMap(URL.init), let token { take(Credentials(server: url, token: token)) } else if signedOut { take(nil) }
    }
}

extension WatchModel: WCSessionDelegate {
    nonisolated func session(_ session: WCSession, activationDidCompleteWith state: WCSessionActivationState, error: Error?) {
        read(session.receivedApplicationContext)
    }

    nonisolated func session(_ session: WCSession, didReceiveApplicationContext context: [String: Any]) { read(context) }

    private nonisolated func read(_ context: [String: Any]) {
        let server = context["server"] as? String, token = context["token"] as? String, out = context["signedOut"] != nil
        Task { @MainActor in self.received(server: server, token: token, signedOut: out) }
    }
}
