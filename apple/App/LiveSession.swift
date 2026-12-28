import ActivityKit
import Foundation

/// Keeps the Live Activity in step with the session. The server does that with pushes to the
/// tokens registered here; while the app is open it does so itself, so it also works without.
@MainActor
final class LiveSession {
    static let shared = LiveSession()
    private var watching = false
    /// Token by kind, to register again after a new sign-in.
    private var tokens: [String: String] = [:]

    func start() {
        guard ActivityAuthorizationInfo().areActivitiesEnabled else { return }
        for (kind, token) in tokens { register(token, kind) }
        if watching { return }
        watching = true
        Task {
            for await data in Activity<DoggofonAttributes>.pushToStartTokenUpdates { keep(data, "activity") }
        }
        Task {
            for await a in Activity<DoggofonAttributes>.activityUpdates {
                dropDuplicate(a)
                watch(a)
            }
        }
        for a in Activity<DoggofonAttributes>.activities { watch(a) }
    }

    /// Matches the activity to what the server says right now.
    func sync(_ s: LiveState) {
        let running = s.session
        for a in Activity<DoggofonAttributes>.activities where a.activityState == .active || a.activityState == .stale {
            let id = a.id
            if a.attributes.session != running?.id {
                var last = a.content.state
                guard last.end == 0 else { continue }
                last.end = s.now.timeIntervalSince1970
                last.text = L("home.together")
                last.tone = "calm"
                let content = ActivityContent(state: last, staleDate: nil)
                Task { await Self.end(id, content, .after(.now.addingTimeInterval(60))) }
            } else if a.content.state != Self.content(s) || a.activityState == .stale {
                let content = ActivityContent(state: Self.content(s), staleDate: .now.addingTimeInterval(Self.stale))
                Task { await Self.update(id, content) }
            }
        }
        guard let running, ActivityAuthorizationInfo().areActivitiesEnabled, !dismissed.contains(running.id),
              !Activity<DoggofonAttributes>.activities.contains(where: { $0.attributes.session == running.id }) else { return }
        // Swiping it away means not wanting it: only one try per session.
        dismissed.insert(running.id)
        _ = try? Activity.request(attributes: DoggofonAttributes(session: running.id, start: running.start.timeIntervalSince1970),
                                  content: ActivityContent(state: Self.content(s), staleDate: .now.addingTimeInterval(Self.stale)), pushType: .token)
    }

    /// Ends everything, for signing out.
    func clear() {
        tokens = tokens.filter { $0.key == "activity" }
        for a in Activity<DoggofonAttributes>.activities {
            let id = a.id
            Task { await Self.end(id, nil, .immediate) }
        }
    }

    private var dismissed: Set<Int64> = []
    /// As long as the server's own limit.
    private static let stale: TimeInterval = 21 * 60

    private static func content(_ s: LiveState) -> DoggofonAttributes.ContentState {
        // Whole seconds, so that rounding on the way never looks like a change.
        .init(text: s.mood.text, tone: s.mood.tone, since: s.mood.since.timeIntervalSince1970.rounded(.down), end: 0)
    }

    /// A push may start one the app has started already: keep the older one.
    private func dropDuplicate(_ a: Activity<DoggofonAttributes>) {
        let same = Activity<DoggofonAttributes>.activities.filter { $0.attributes.session == a.attributes.session }
        guard same.count > 1, same.first?.id != a.id else { return }
        let id = a.id
        Task { await Self.end(id, nil, .immediate) }
    }

    private func watch(_ a: Activity<DoggofonAttributes>) {
        let kind = "activity:\(a.attributes.session)"
        dismissed.insert(a.attributes.session)
        Task { for await data in a.pushTokenUpdates { keep(data, kind) } }
    }

    private func keep(_ data: Data, _ kind: String) {
        let token = data.map { String(format: "%02x", $0) }.joined()
        tokens[kind] = token
        register(token, kind)
    }

    private func register(_ token: String, _ kind: String) {
        Task {
            for wait in [0, 3, 15] {
                try? await Task.sleep(for: .seconds(wait))
                if (try? await Model.shared.api?.registerPush(token: token, kind: kind)) != nil { return }
            }
        }
    }

    // Activities are not Sendable: these look one up again where they act on it.
    nonisolated private static func end(_ id: String, _ c: ActivityContent<DoggofonAttributes.ContentState>?, _ policy: ActivityUIDismissalPolicy) async {
        await Activity<DoggofonAttributes>.activities.first { $0.id == id }?.end(c, dismissalPolicy: policy)
    }

    nonisolated private static func update(_ id: String, _ c: ActivityContent<DoggofonAttributes.ContentState>) async {
        await Activity<DoggofonAttributes>.activities.first { $0.id == id }?.update(c)
    }
}
