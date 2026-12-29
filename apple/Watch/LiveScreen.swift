import AVKit
import SwiftUI

/// The live picture over the whole display. The crown zooms, a finger moves the picture.
struct LiveScreen: View {
    @Environment(WatchModel.self) private var model
    @Environment(\.scenePhase) private var phase
    @State private var live = LivePlayer()
    @State private var zoom = 1.0
    @State private var moved = CGSize.zero
    @GestureState private var drag = CGSize.zero
    @State private var controls = true
    /// Counts what somebody does, so that the buttons go a while after the last time.
    @State private var touched = 0

    private struct Shown: Equatable { let camera: String?, on: Bool }

    var body: some View {
        let camera = model.camera
        GeometryReader { g in
            // Fills the display; the player itself would leave bars.
            let height = max(g.size.height, g.size.width / live.shape) * zoom, width = height * live.shape
            let at = kept(moved, drag, CGSize(width: width - g.size.width, height: height - g.size.height))
            VideoPlayer(player: live.player).allowsHitTesting(false)
                .frame(width: width, height: height).offset(at).frame(width: g.size.width, height: g.size.height).clipped()
                .contentShape(.rect)
                .gesture(DragGesture(minimumDistance: 6).updating($drag) { v, s, _ in s = v.translation }
                    .onEnded { moved = kept(moved, $0.translation, CGSize(width: width - g.size.width, height: height - g.size.height)) })
                .onTapGesture { withAnimation { controls.toggle() }; touched += 1 }
        }
        .background(.black)
        .overlay(alignment: .top) { LinearGradient(colors: [.black.opacity(0.7), .clear], startPoint: .top, endPoint: .bottom).frame(height: 76).allowsHitTesting(false) }
        .overlay { if live.behind == nil { ProgressView() } }
        .overlay(alignment: .topTrailing) {
            if let s = live.behind {
                HStack(spacing: 4) { Circle().fill(.red).frame(width: 7, height: 7); Text(L("watch.behind", s)).monospacedDigit() }
                    .font(.system(.caption2, design: .rounded, weight: .semibold)).padding(.horizontal, 8).padding(.vertical, 3).background(.black.opacity(0.5), in: .capsule)
                    .padding(.top, 36).padding(.trailing, 14).allowsHitTesting(false)
            }
        }
        .overlay(alignment: .bottom) { if controls, let camera { bar(camera).transition(.opacity) } }
        .ignoresSafeArea()
        .focusable().digitalCrownRotation($zoom, from: 1, through: 4, sensitivity: .low, isContinuous: false)
        .onChange(of: camera?.id) { zoom = 1; moved = .zero }
        .task(id: Shown(camera: camera?.id, on: phase != .background)) {
            if phase != .background, let c = model.credentials, let camera { await live.play(camera.id, c) }
        }
        .task(id: touched) {
            try? await Task.sleep(for: .seconds(5))
            if !Task.isCancelled { withAnimation { controls = false } }
        }
    }

    /// Never shows what is beyond the edge of the picture.
    private func kept(_ a: CGSize, _ b: CGSize, _ spare: CGSize) -> CGSize {
        func one(_ v: CGFloat, _ spare: CGFloat) -> CGFloat { min(max(0, spare) / 2, max(-max(0, spare) / 2, v)) }
        return CGSize(width: one(a.width + b.width, spare.width), height: one(a.height + b.height, spare.height))
    }

    private func bar(_ camera: Camera) -> some View {
        HStack {
            Button { model.next(); touched += 1 } label: {
                HStack(spacing: 5) {
                    Text(camera.name).lineLimit(1)
                    if model.several { Image(systemName: "chevron.right").imageScale(.small) }
                }
                .font(.system(.footnote, design: .rounded, weight: .semibold)).padding(.horizontal, 10).frame(minHeight: 30).background(.black.opacity(0.5), in: .capsule)
                // Small to look at, but easy to hit.
                .padding(.vertical, 8).contentShape(.rect)
            }
            .allowsHitTesting(model.several)
            Spacer(minLength: 6)
            Button { live.sound.toggle(); touched += 1 } label: {
                Image(systemName: live.sound ? "speaker.wave.2.fill" : "speaker.slash.fill").font(.footnote).frame(width: 34, height: 34).background(.black.opacity(0.5), in: .circle).padding(6).contentShape(.rect)
            }
            .accessibilityLabel(L(live.sound ? "status.mute" : "status.listen"))
        }
        .buttonStyle(.plain).foregroundStyle(.white)
        // Clear of the round corners.
        .padding(.leading, 20).padding(.trailing, 14).padding(.bottom, 6)
    }
}
