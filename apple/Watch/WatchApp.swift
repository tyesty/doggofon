import AVKit
import SwiftUI

@main
struct DoggofonWatchApp: App {
    @Environment(\.scenePhase) private var phase
    private let model = WatchModel.shared

    init() { WatchModel.shared.start() }

    var body: some Scene {
        WindowGroup { NavigationStack { LiveView() }.environment(model) }
            .onChange(of: phase, initial: true) { _, p in
                if p == .background { model.disconnect() } else { model.connect() }
            }
    }
}

/// The live picture over the whole display.
struct LiveView: View {
    @Environment(WatchModel.self) private var model
    @Environment(\.scenePhase) private var phase
    @State private var live = LivePlayer()

    var body: some View {
        if model.credentials == nil { Message(L("watch.signIn")) }
        else if model.offline { Message(L("error.offline")) }
        else if let state = model.state {
            if let camera = model.camera { picture(camera, state) } else { Message(L("status.noneConnected")) }
        } else { ProgressView() }
    }

    private struct Shown: Equatable { let camera: String, on: Bool }

    private func picture(_ camera: Camera, _ state: LiveState) -> some View {
        GeometryReader { g in
            // Fills the display; the player itself would leave bars.
            let height = max(g.size.height, g.size.width / live.shape)
            VideoPlayer(player: live.player).allowsHitTesting(false)
                .frame(width: height * live.shape, height: height).frame(width: g.size.width, height: g.size.height).clipped()
        }
        // Keeps the clock readable on a bright picture.
        .overlay(alignment: .top) { LinearGradient(colors: [.black.opacity(0.7), .clear], startPoint: .top, endPoint: .bottom).frame(height: 76) }
        .overlay { if live.behind == nil { ProgressView() } }
        .overlay(alignment: .bottom) { bar(camera) }
        .ignoresSafeArea()
        .toolbar {
            if let s = live.behind {
                ToolbarItem(placement: .topBarLeading) {
                    HStack(spacing: 4) { Circle().fill(.red).frame(width: 7, height: 7); Text(L("watch.behind", s)).monospacedDigit() }
                        .font(.system(.footnote, design: .rounded, weight: .semibold)).fixedSize()
                }
            }
        }
        .task(id: Shown(camera: camera.id, on: phase != .background)) {
            if phase != .background, let c = model.credentials { await live.play(camera.id, c) }
        }
    }

    private func bar(_ camera: Camera) -> some View {
        HStack {
            Button { model.next() } label: {
                HStack(spacing: 5) {
                    Text(camera.name).lineLimit(1)
                    if model.cameras.count > 1 { Image(systemName: "chevron.right").imageScale(.small) }
                }
                .font(.system(.footnote, design: .rounded, weight: .semibold)).padding(.horizontal, 10).frame(minHeight: 30).background(.black.opacity(0.5), in: .capsule)
                // Small to look at, but easy to hit.
                .padding(.vertical, 8).contentShape(.rect)
            }
            .disabled(model.cameras.count < 2)
            Spacer(minLength: 6)
            Button { live.sound.toggle() } label: {
                Image(systemName: live.sound ? "speaker.wave.2.fill" : "speaker.slash.fill").font(.footnote).frame(width: 34, height: 34).background(.black.opacity(0.5), in: .circle).padding(6).contentShape(.rect)
            }
            .accessibilityLabel(L(live.sound ? "status.mute" : "status.listen"))
        }
        .buttonStyle(.plain).foregroundStyle(.white)
        // Clear of the round corners.
        .padding(.leading, 20).padding(.trailing, 14).padding(.bottom, 6)
    }
}

private struct Message: View {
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
