import SwiftUI
import UserNotifications

/// What the whole app shares: sign-in, live state and where notifications lead.
@MainActor @Observable
final class Model {
    static let shared = Model()

    private(set) var credentials = Model.testCredentials ?? Keychain.load()
    /// nil when it is older than `grace`, so nothing outdated is ever shown as current.
    private(set) var state: LiveState?
    private(set) var failure: DoggofonError?
    var tab = Tab.home
    var history: [Int64] = []
    var pushOff = false
    /// Why the server could not be introduced to the relay; without that there are no notifications.
    private(set) var relayProblem: String?

    enum Tab { case home, history, progress }

    var api: API? { credentials.map(API.init) }

    /// Debug builds can start signed in to a test server: DOGGOFON_TEST_SERVER and DOGGOFON_TEST_TOKEN.
    private static var testCredentials: Credentials? {
        #if DEBUG
        let env = ProcessInfo.processInfo.environment
        if let url = env["DOGGOFON_TEST_SERVER"].flatMap(URL.init), let token = env["DOGGOFON_TEST_TOKEN"] {
            // Kept on iOS, which relaunches the app without these variables.
            let c = Credentials(server: url, token: token)
            #if os(iOS)
            Keychain.save(c)
            #endif
            return c
        }
        #endif
        return nil
    }

    /// How long the connection may be gone before anybody hears of it.
    private static let grace: TimeInterval = 10

    @ObservationIgnored private var listener: Task<Void, Never>?

    func connect() {
        guard let api, listener == nil else { return }
        #if os(iOS)
        LiveSession.shared.start()
        Task { await introduce() }
        #endif
        // Whoever signs in again finds the address already entered.
        UserDefaults.standard.set(api.credentials.server.absoluteString, forKey: "server")
        listener = Task {
            var since = Date.now
            while !Task.isCancelled {
                do {
                    for try await s in api.live() { Texts.dog = s.dog; state = s; failure = nil; since = .now; sync(s) }
                } catch let e as DoggofonError where e.code == "login_required" {
                    forget()
                    return
                } catch {}
                if Task.isCancelled { return }
                let down = Date.now.timeIntervalSince(since) > Self.grace
                if down { state = nil; failure = DoggofonError(code: "offline") }
                try? await Task.sleep(for: .seconds(down ? 2 : 0.5))
            }
        }
    }

    private func sync(_ s: LiveState) {
        #if os(iOS)
        LiveSession.shared.sync(s)
        #endif
    }

    func disconnect() {
        listener?.cancel()
        listener = nil
        state = nil
        failure = nil
    }

    func signedIn(_ c: Credentials) {
        Keychain.save(c)
        credentials = c
        connect()
        #if os(iOS)
        WatchLink.shared.send()
        Task { await askForPush() }
        #endif
    }

    func signOut() async throws {
        // Without the server's answer this device would go on getting notifications.
        do { try await api?.signOut() } catch let e as DoggofonError where e.code == "login_required" {}
        forget()
    }

    private func forget() {
        disconnect()
        #if os(iOS)
        LiveSession.shared.clear()
        #endif
        Keychain.clear()
        credentials = nil
        #if os(iOS)
        WatchLink.shared.send()
        relayProblem = nil
        #endif
        history = []
        tab = .home
    }

    #if os(iOS)
    func introduce() async {
        do {
            try await api?.introduceToRelay()
            relayProblem = nil
        } catch let e as DoggofonError where e.code.hasPrefix("push_") { relayProblem = e.localizedDescription } catch {}
    }

    func askForPush() async {
        let ok = (try? await UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound])) ?? false
        pushOff = !ok
        if ok { UIApplication.shared.registerForRemoteNotifications() }
    }
    #endif

    /// Somebody wants to see the dog now.
    func watch() {
        history = []
        tab = .home
    }

    func open(session: Int64) {
        history = [session]
        tab = .history
    }
}
