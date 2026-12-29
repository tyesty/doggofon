import SwiftUI
import UserNotifications

@main
struct DoggofonApp: App {
    @UIApplicationDelegateAdaptor(AppDelegate.self) private var delegate
    @Environment(\.scenePhase) private var phase
    private let model = Model.shared

    var body: some Scene {
        WindowGroup { RootView().environment(model).tint(.main).foregroundStyle(Color.ink) }
            .onChange(of: phase, initial: true) { _, p in
                switch p {
                case .active:
                    model.connect()
                    if model.credentials != nil { Task { await model.askForPush() } }
                case .background: model.disconnect()
                default: break
                }
            }
    }
}

final class AppDelegate: NSObject, UIApplicationDelegate, @preconcurrency UNUserNotificationCenterDelegate {
    func application(_ application: UIApplication, didFinishLaunchingWithOptions options: [UIApplication.LaunchOptionsKey: Any]? = nil) -> Bool {
        UNUserNotificationCenter.current().delegate = self
        // Shown when a notification with a picture is held down, and on the Apple Watch.
        UNUserNotificationCenter.current().setNotificationCategories([UNNotificationCategory(identifier: "picture", actions: [
            UNNotificationAction(identifier: "live", title: L("status.watch"), options: .foreground, icon: UNNotificationActionIcon(systemImageName: "play.fill")),
        ], intentIdentifiers: [])])
        for (style, key) in [(UIFont.TextStyle.largeTitle, \UINavigationBar.largeTitleTextAttributes), (.headline, \.titleTextAttributes)] {
            let base = UIFontDescriptor.preferredFontDescriptor(withTextStyle: style).withSymbolicTraits(.traitBold)
            if let round = base?.withDesign(.rounded) { UINavigationBar.appearance()[keyPath: key] = [.font: UIFont(descriptor: round, size: 0), .foregroundColor: UIColor(Color.ink)] }
        }
        WatchLink.shared.start()
        // iOS also launches the app in the background, to hand over the token of an activity a push has started.
        if Model.shared.credentials != nil { LiveSession.shared.start() }
        return true
    }

    func application(_ application: UIApplication, didRegisterForRemoteNotificationsWithDeviceToken deviceToken: Data) {
        let token = deviceToken.map { String(format: "%02x", $0) }.joined()
        Task {
            for wait in [0, 5, 30] {
                try? await Task.sleep(for: .seconds(wait))
                if (try? await Model.shared.api?.registerPush(token: token)) != nil { return }
            }
        }
    }

    // Completion handlers on purpose: UIKit aborts when the async variants answer from another thread.
    func userNotificationCenter(_ center: UNUserNotificationCenter, willPresent notification: UNNotification,
                                withCompletionHandler done: @escaping (UNNotificationPresentationOptions) -> Void) {
        done([.banner, .sound])
    }

    func userNotificationCenter(_ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse,
                                withCompletionHandler done: @escaping () -> Void) {
        if response.actionIdentifier == "live" { Model.shared.watch() } else if let id = response.notification.request.content.userInfo["session"] as? NSNumber { Model.shared.open(session: id.int64Value) }
        done()
    }
}

struct RootView: View {
    @Environment(Model.self) private var model
    @State private var splash = true

    var body: some View {
        content.overlay {
            if splash {
                Image("Splash")
                    .frame(maxWidth: .infinity, maxHeight: .infinity).background(Color.paper).ignoresSafeArea().accessibilityHidden(true).transition(.opacity)
            }
        }
        .task {
            // Goes on from the launch screen until there is something to show, but never holds anybody up.
            let start = Date.now
            while model.credentials != nil, model.state == nil, model.failure == nil, Date.now.timeIntervalSince(start) < 3 { try? await Task.sleep(for: .milliseconds(50)) }
            try? await Task.sleep(for: .seconds(max(0, 0.8 - Date.now.timeIntervalSince(start))))
            withAnimation(.easeOut(duration: 0.3)) { splash = false }
        }
    }

    @ViewBuilder private var content: some View {
        @Bindable var model = model
        if model.credentials == nil {
            SignInView()
        } else {
            TabView(selection: $model.tab) {
                SwiftUI.Tab(L("nav.home"), systemImage: "house", value: .home) { HomeView() }
                SwiftUI.Tab(L("nav.history"), systemImage: "clock.arrow.circlepath", value: .history) { HistoryView() }
                SwiftUI.Tab(L("nav.progress"), systemImage: "chart.line.uptrend.xyaxis", value: .progress) { ProgressScreen() }
            }
        }
    }
}
