import SwiftUI
import WatchKit

/// What a camera sees, fetched again and again while somebody looks.
struct CameraPicture: View {
    @Environment(WatchModel.self) private var model
    @Environment(\.scenePhase) private var phase
    let camera: Camera?
    let every: Double
    @State private var image: UIImage?

    var body: some View {
        Color.card
            .overlay { if camera?.picture == true, let image { Image(uiImage: image).resizable().scaledToFill() } else { Image(systemName: camera?.picture == true ? "video" : "video.slash").font(.title3).foregroundStyle(Color.quiet) } }
            .clipped().accessibilityHidden(true)
            .task(id: "\(camera?.id ?? "")-\(camera?.picture == true)-\(phase == .active)") {
                guard let camera, camera.picture, phase == .active else { return }
                while !Task.isCancelled {
                    // Without an answer the last picture would soon be wrong.
                    let next = (try? await model.api?.picture(camera: camera.id)).flatMap { UIImage(data: $0) }
                    if Task.isCancelled { return }
                    image = next
                    try? await Task.sleep(for: .seconds(every))
                }
            }
    }
}

/// How the dog is, over a fresh picture. A tap starts the video.
struct NowPage: View {
    @Environment(WatchModel.self) private var model
    let state: LiveState
    let watch: () -> Void
    @ScaledMetric(relativeTo: .title3) private var size: CGFloat = 21
    /// Dark enough for white letters.
    private static let loud = Color(red: 0.69, green: 0.31, blue: 0.05)

    var body: some View {
        let camera = model.camera, loud = state.mood.tone == "sound"
        let ground = loud ? Self.loud : .black
        Button(action: watch) {
            GeometryReader { g in
                // The words get a ground of their own, so they never lie on the dog.
                CameraPicture(camera: camera, every: 3).frame(height: g.size.height * 0.8)
                    .overlay { LinearGradient(stops: [.init(color: .black.opacity(0.6), location: 0), .init(color: .clear, location: 0.3), .init(color: .clear, location: 0.72), .init(color: ground, location: 1)], startPoint: .top, endPoint: .bottom) }
            }
            .background(ground)
            .overlay(alignment: .bottom) {
                HStack(spacing: 6) {
                    VStack(alignment: .leading, spacing: 0) {
                        ViewThatFits(in: .horizontal) {
                            ForEach([1, 0.9, 0.8, 0.72], id: \.self) { mood($0).fixedSize() }
                            mood(0.8).lineLimit(2).minimumScaleFactor(0.7)
                        }
                        Text(under(camera)).font(.footnote).monospacedDigit().foregroundStyle(.white.opacity(0.8)).lineLimit(1).minimumScaleFactor(0.75)
                    }
                    Spacer(minLength: 0)
                    if camera?.picture == true { Image(systemName: "play.fill").font(.body).foregroundStyle(Color.onMain).frame(width: 40, height: 40).background(Color.main, in: .circle) }
                }
                .foregroundStyle(.white).padding(.horizontal, 16).padding(.bottom, 14)
            }
            .contentShape(.rect)
        }
        .buttonStyle(.plain).ignoresSafeArea().allowsHitTesting(camera?.picture == true)
        .accessibilityElement(children: .combine).accessibilityHint(camera?.picture == true ? L("status.watch") : "")
    }

    private func mood(_ share: CGFloat) -> Text { Text(state.mood.text).font(.system(size: size * share, weight: .heavy, design: .rounded)) }

    private func under(_ camera: Camera?) -> String {
        if state.cameras.allSatisfy(\.off) { return L("status.noneConnected") }
        guard camera?.picture == true else { return L("status.blind") }
        let seconds = Int(state.now.timeIntervalSince(state.mood.since))
        return L("home.sinceMood", duration(seconds < 60 ? seconds : seconds / 60 * 60)) // no seconds after the first minute: there is little room
    }
}

/// Which camera the first page shows.
struct CamerasPage: View {
    @Environment(WatchModel.self) private var model
    let choose: (String?) -> Void
    /// The names need the room more than the pictures.
    private static let small = WKInterfaceDevice.current().screenBounds.width < 180

    var body: some View {
        let single = model.cameras.first { $0.id == model.pick }?.id
        ScrollView {
            VStack(spacing: 6) {
                if model.cameras.count > 1 {
                    row(L("status.auto"), on: single == nil) { choose(nil) } picture: { Image(systemName: "sparkles").font(.title3).foregroundStyle(Color.main).frame(maxWidth: .infinity, maxHeight: .infinity).background(Color.paper) } state: { Text(L("status.autoText")) }
                }
                ForEach(model.cameras) { c in
                    row(c.name, on: c.id == single) { choose(c.id) } picture: { CameraPicture(camera: c, every: 10) } state: { StateLine(camera: c) }
                        .disabled(!c.picture)
                }
            }
            .padding(.trailing, 8) // beside the dots of the pages
        }
        .navigationTitle(L("nav.cameras")).containerBackground(.black, for: .tabView)
    }

    private func row(_ name: String, on: Bool, action: @escaping () -> Void, @ViewBuilder picture: () -> some View, @ViewBuilder state: () -> some View) -> some View {
        Button(action: action) {
            HStack(spacing: 8) {
                picture().frame(width: Self.small ? 42 : 58, height: Self.small ? 34 : 42).clipShape(.rect(cornerRadius: 10))
                VStack(alignment: .leading, spacing: 0) {
                    Text(name).font(.system(.body, design: .rounded, weight: .semibold))
                    state().font(.caption).foregroundStyle(Color.quiet)
                }
                .lineLimit(1).minimumScaleFactor(0.8)
                Spacer(minLength: 0)
            }
            .padding(6).background(Color.card, in: .rect(cornerRadius: 16))
            .overlay { if on { RoundedRectangle(cornerRadius: 16).strokeBorder(Color.main, lineWidth: 2) } }
        }
        .buttonStyle(.plain).accessibilityAddTraits(on ? .isSelected : [])
    }
}

private struct WideButton: ButtonStyle {
    var main = false
    @Environment(\.isEnabled) private var enabled
    func makeBody(configuration: Configuration) -> some View {
        configuration.label.font(.system(.body, design: .rounded, weight: .semibold)).lineLimit(1).minimumScaleFactor(0.65)
            .padding(.horizontal, 10).frame(maxWidth: .infinity, minHeight: 44).foregroundStyle(main ? Color.onMain : .ink)
            .background(main ? Color.main : .rail, in: .capsule).opacity(enabled ? (configuration.isPressed ? 0.7 : 1) : 0.5)
    }
}

/// The time alone so far, a voice for the dog, and coming home.
struct SoFarPage: View {
    @Environment(WatchModel.self) private var model
    @Environment(\.scenePhase) private var phase
    let run: Session
    let now: Date
    @State private var data: SessionDetail?
    @State private var voices: [Voice] = []
    @State private var pickVoice = false
    @State private var asking = false
    @State private var busy = false
    @State private var note: String?

    var body: some View {
        // The voice comes from where the dog is, or else from any device that can play it.
        let speaker = model.camera.flatMap { $0.speaker ? $0 : nil } ?? model.cameras.first(where: \.speaker)
        ScrollView {
            VStack(spacing: 8) {
                if let data { Band(session: data, end: now, height: 22) } else { ProgressView().frame(height: 22) }
                // Here and not below the buttons, where the round corners would cut it.
                Group {
                    if let note { Text(note) } else if let n = data?.summary.sounds.episodes {
                        HStack { Text(clock(run.start)); Spacer(); Text(n == 0 ? L("home.noSound") : L("home.sounds", "\(n)")) }
                    }
                }
                .font(.footnote).foregroundStyle(Color.quiet).monospacedDigit().frame(minHeight: 18).padding(.bottom, 4)
                if let speaker, !voices.isEmpty {
                    Button { if voices.count == 1 { play(voices[0], on: speaker) } else { pickVoice = true } } label: { Label(L("soothe.play"), systemImage: "megaphone") }
                        .buttonStyle(WideButton())
                        .confirmationDialog(L("soothe.pick"), isPresented: $pickVoice, titleVisibility: .visible) { ForEach(voices) { v in Button(v.name) { play(v, on: speaker) } } }
                }
                // Asks first, because a sleeve can touch a watch.
                Button { asking = true } label: { Label(L("home.stop"), systemImage: "door.left.hand.open") }
                    .buttonStyle(WideButton(main: true)).disabled(busy)
                    .confirmationDialog(L("watch.stopAsk"), isPresented: $asking, titleVisibility: .visible) { Button(L("home.stop")) { stop() } }
            }
            .padding(.trailing, 8)
        }
        .navigationTitle(L("home.soFar")).containerBackground(.black, for: .tabView)
        .task(id: "\(run.id)-\(phase == .active)") {
            guard phase == .active, let api = model.api else { return }
            if let v = try? await api.soothe().voices { voices = v }
            while !Task.isCancelled {
                if let d = try? await api.session(run.id) { data = d }
                try? await Task.sleep(for: .seconds(30))
            }
        }
    }

    private func play(_ v: Voice, on camera: Camera) {
        guard let api = model.api else { return }
        Task {
            do {
                try await api.play(v.id, camera: camera.id)
                WKInterfaceDevice.current().play(.success)
                note = L("soothe.playing", v.name)
            } catch { fail(error) }
            try? await Task.sleep(for: .seconds(4))
            note = nil
        }
    }

    private func stop() {
        guard let api = model.api else { return }
        busy = true
        Task {
            defer { busy = false }
            do { _ = try await api.setAlone(false); WKInterfaceDevice.current().play(.success) } catch { fail(error) }
        }
    }

    private func fail(_ error: Error) {
        WKInterfaceDevice.current().play(.failure)
        note = error.localizedDescription
    }
}

/// Nothing is recorded; one tap before leaving changes that.
struct PausePage: View {
    @Environment(WatchModel.self) private var model
    @State private var busy = false
    @State private var problem: String?

    var body: some View {
        VStack(spacing: 6) {
            Image("Mark").resizable().scaledToFit().frame(maxHeight: 66).clipShape(.rect(cornerRadius: 14)).accessibilityHidden(true)
            Text(problem ?? L(model.cameras.isEmpty ? "status.noneConnected" : "home.together")).font(.system(.headline, design: .rounded, weight: .bold)).multilineTextAlignment(.center).lineLimit(2).minimumScaleFactor(0.7)
            Spacer(minLength: 0)
            Button(action: start) { Label(L("home.start"), systemImage: "door.left.hand.closed") }.buttonStyle(WideButton(main: true)).disabled(busy)
        }
        .padding(.horizontal, 4).frame(maxHeight: .infinity).containerBackground(.black, for: .tabView)
    }

    private func start() {
        guard let api = model.api else { return }
        busy = true
        problem = nil
        Task {
            defer { busy = false }
            do { _ = try await api.setAlone(true); WKInterfaceDevice.current().play(.success) } catch { problem = error.localizedDescription; WKInterfaceDevice.current().play(.failure) }
        }
    }
}
