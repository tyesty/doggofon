import SwiftUI

@main
struct DoggofonWatchApp: App {
    @WKApplicationDelegateAdaptor(WatchDelegate.self) private var delegate
    @Environment(\.scenePhase) private var phase
    private let model = WatchModel.shared

    init() { WatchModel.shared.start() }

    var body: some Scene {
        WindowGroup { RootView().environment(model).tint(.main) }
            .onChange(of: phase, initial: true) { _, p in
                if p == .background { model.disconnect() } else { model.connect() }
            }
        WKNotificationScene(controller: NoticeController.self, category: "picture")
    }
}

/// Pages one below the other; the crown turns them.
struct RootView: View {
    @Environment(WatchModel.self) private var model
    @State private var page = Page.now

    enum Page { case now, cameras, soFar }

    var body: some View {
        @Bindable var model = model
        if model.credentials == nil { Message(L("watch.signIn")) }
        else if model.offline { Message(L("error.offline")) }
        else if let state = model.state {
            NavigationStack {
                TabView(selection: $page) {
                    Group { if state.session == nil { PausePage() } else { NowPage(state: state) { model.live = true } } }.tag(Page.now)
                    if !model.cameras.isEmpty { CamerasPage { choose($0, paused: state.session == nil) }.tag(Page.cameras) }
                    if let run = state.session { SoFarPage(run: run, now: state.now).tag(Page.soFar) }
                }
                .tabViewStyle(.verticalPage)
            }
            .onChange(of: state.session?.id) { page = .now; if !model.live { model.pick = nil } }
            .fullScreenCover(isPresented: $model.live) { LiveScreen() }
        } else { ProgressView() }
    }

    /// The first page shows the chosen camera. During a pause there is no such page, so it goes to the video.
    private func choose(_ camera: String?, paused: Bool) {
        model.pick = camera
        if paused { model.live = true } else { withAnimation { page = .now } }
    }
}

struct Message: View {
    let text: String
    init(_ text: String) { self.text = text }
    var body: some View {
        VStack(spacing: 10) {
            Image("Mark").resizable().frame(width: 64, height: 64).clipShape(.rect(cornerRadius: 14)).accessibilityHidden(true)
            Text(text).font(.system(.body, design: .rounded, weight: .semibold)).multilineTextAlignment(.center).minimumScaleFactor(0.7)
        }
        .padding(.horizontal, 6)
    }
}
