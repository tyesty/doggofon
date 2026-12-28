import SwiftUI

struct CameraModeView: View {
    @Environment(Model.self) private var model
    @AppStorage("cameraName") private var name = Device.name
    @AppStorage("resolution") private var resolution = Resolution.normal
    @State private var film = Filming.shared
    @State private var busy = false

    var body: some View {
        ScrollView {
            VStack(spacing: 16) {
                PageTitle(L("film.title"))
                if let p = film.problem { Notice(text: p) }
                if film.denied {
                    Notice(text: L("film.denied"))
                    Button(L("film.settings")) { UIApplication.shared.open(URL(string: UIApplication.openSettingsURLString)!) }.buttonStyle(.bordered)
                }
                HStack(alignment: .top) {
                    Text(L("film.hint")).foregroundStyle(Color.quiet)
                    Help(text: L("film.help"))
                }
                VStack(alignment: .leading, spacing: 6) {
                    Text(L("film.name")).font(.subheadline.weight(.semibold))
                    TextField(L("film.name"), text: $name).padding(14).background(Color.card, in: .rect(cornerRadius: 14))
                }
                HStack(spacing: 0) {
                    Text(L("film.resolution")).font(.subheadline.weight(.semibold))
                    Help(text: L("film.resolutionHelp"))
                    Spacer()
                    Picker(L("film.resolution"), selection: $resolution) { ForEach(Resolution.allCases) { Text(L("film.resolution.\($0.rawValue)")).tag($0) } }.labelsHidden()
                }
                Button(L("film.start")) {
                    busy = true
                    Task { await film.start([.init(device: "", name: name.trimmingCharacters(in: .whitespaces))]); busy = false }
                }
                .buttonStyle(MainButton()).disabled(busy || model.state == nil || name.trimmingCharacters(in: .whitespaces).isEmpty)
            }
            .padding(.horizontal, 16).padding(.bottom, 16).frame(maxWidth: 560).frame(maxWidth: .infinity)
        }
        .background(Color.paper).page(L("film.title"))
        .onChange(of: Shot.known(""), initial: true) { _, n in if let n { name = n } }
        .fullScreenCover(isPresented: Binding(get: { film.on }, set: { _ in })) { FilmingView(film: film) }
    }
}

private struct FilmingView: View {
    let film: Filming
    @State private var dark = false
    @State private var brightness: CGFloat?
    @State private var touched = Date.now

    var body: some View {
        ZStack {
            Color.black
            VideoView(track: film.shots.first?.track)
            if dark {
                // Black pixels and low brightness: a bright screen would warm the device and bother the dog.
                Color.black.overlay { Text(L("film.wake")).font(.footnote).foregroundStyle(.white.opacity(0.35)) }
            } else {
                VStack {
                    Label { Text(film.text) } icon: { Circle().fill(film.fine ? Color.calm : Color.sound).frame(width: 10, height: 10) }
                        .padding(12).background(.black.opacity(0.6), in: .capsule)
                    Spacer()
                    HStack(spacing: 12) {
                        round("moon.fill", L("film.dark")) { darken() }
                        Button { film.stop() } label: { Text(L("film.stop")).font(.headline).padding(.horizontal, 28).frame(minHeight: 56) }.background(.white, in: .capsule).foregroundStyle(.black)
                        round("arrow.triangle.2.circlepath.camera", L("film.flip")) { Task { await film.shots.first?.flip() } }
                    }
                }
                .foregroundStyle(.white).padding(.vertical, 64)
            }
        }
        .ignoresSafeArea().contentShape(.rect).onTapGesture { light() }.statusBarHidden(dark).persistentSystemOverlays(dark ? .hidden : .automatic)
        .task(id: touched) {
            try? await Task.sleep(for: .seconds(60))
            if !Task.isCancelled, !dark { darken() }
        }
        .onDisappear { light() }
    }

    private func round(_ icon: String, _ name: String, action: @escaping () -> Void) -> some View {
        Button(action: action) { Image(systemName: icon).font(.title3).frame(width: 56, height: 56) }.background(.black.opacity(0.6), in: .circle).accessibilityLabel(name)
    }

    private var screen: UIScreen? { (UIApplication.shared.connectedScenes.first as? UIWindowScene)?.screen }

    private func darken() {
        brightness = screen?.brightness
        screen?.brightness = 0
        dark = true
    }

    private func light() {
        if let brightness { screen?.brightness = brightness }
        brightness = nil
        dark = false
        touched = .now
    }
}
