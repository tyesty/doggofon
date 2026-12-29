import AVFoundation
import SwiftUI
@preconcurrency import WebRTC

/// Turns a Mac into a camera for Doggofon. Watching happens in the browser.
@main
struct MacApp: App {
    @NSApplicationDelegateAdaptor(AppDelegate.self) private var delegate
    private let model = Model.shared
    private let film = Filming.shared

    var body: some Scene {
        Window("Doggofon", id: "main") {
            RootView().environment(model).tint(.main).foregroundStyle(Color.ink)
        }
        .windowResizability(.contentSize)
        MenuBarExtra { BarMenu(film: film).environment(model) } label: {
            Image(systemName: !film.on ? "dog" : film.fine ? "dog.fill" : "exclamationmark.triangle.fill")
                .accessibilityLabel("Doggofon: " + (film.on ? film.text : L("mac.off")))
        }
    }
}

final class AppDelegate: NSObject, NSApplicationDelegate {
    func applicationDidFinishLaunching(_ notification: Notification) {
        Device.takeOver()
        Model.shared.connect()
    }
    /// Filming goes on without the window.
    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { false }
}

private struct BarMenu: View {
    @Environment(\.openWindow) private var openWindow
    let film: Filming

    var body: some View {
        Text(film.on ? film.text : L("mac.off"))
        if film.on { Button(L("film.stop")) { film.stop() } }
        Divider()
        Button(L("mac.open")) {
            openWindow(id: "main")
            NSApp.activate()
        }
        Button(L("mac.quit")) { NSApp.terminate(nil) }
    }
}

private struct RootView: View {
    @Environment(Model.self) private var model

    var body: some View {
        Group {
            if model.credentials == nil { SignInView().frame(height: 560) } else { CameraView() }
        }
        .frame(width: 480).fixedSize().background(Color.paper)
    }
}

private struct CameraView: View {
    @Environment(Model.self) private var model
    @AppStorage("resolution") private var resolution = Resolution.normal
    @State private var film = Filming.shared
    @State private var cameras: [Choice] = []
    /// Those that are plugged in, with what macOS calls them.
    @State private var there: [String: String] = [:]
    @State private var busy = false
    @State private var leaving = false
    @State private var naming = false
    @State private var name = ""
    @State private var problem: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 16) {
            HStack(alignment: .top, spacing: 0) {
                Text(L("mac.title")).font(.heading(.title)).accessibilityAddTraits(.isHeader)
                Help(text: L("mac.help"))
                Spacer()
                Button { leaving = true } label: { Image(systemName: "rectangle.portrait.and.arrow.right").frame(width: 36, height: 32).contentShape(.rect) }
                    .buttonStyle(.plain).foregroundStyle(Color.quiet).help(L("signin.out")).accessibilityLabel(L("signin.out"))
            }
            if let text = problem ?? film.problem ?? (model.failure == nil ? nil : L("error.offline")) { Notice(text: text) }
            if film.denied {
                Notice(text: L("mac.denied"))
                Button(L("film.settings")) { NSWorkspace.shared.open(URL(string: "x-apple.systempreferences:com.apple.preference.security?Privacy_Camera")!) }.buttonStyle(.bordered)
            }
            if film.on {
                LazyVGrid(columns: Array(repeating: GridItem(.flexible(), spacing: 12), count: film.shots.count > 1 ? 2 : 1), spacing: 12) {
                    ForEach(film.shots) { Picture(shot: $0, small: film.shots.count > 1) }
                }
                Button(L("film.stop")) { film.stop() }.buttonStyle(MainButton())
            } else {
                if Release.update(model.state) != nil { UpdateHint().cardStyle() }
                Text(L("mac.hint")).foregroundStyle(Color.quiet).fixedSize(horizontal: false, vertical: true)
                VStack(alignment: .leading, spacing: 12) {
                    if let first = cameras.first {
                        HStack(spacing: 6) {
                            Text(L("mac.name")).fontWeight(.semibold)
                            Spacer()
                            Button { name = first.name; naming = true } label: {
                                HStack(spacing: 8) { Text(first.name).lineLimit(1); Image(systemName: "pencil").foregroundStyle(Color.quiet) }.frame(minHeight: 28).contentShape(.rect)
                            }
                            .buttonStyle(.plain).help(L("mac.rename")).accessibilityLabel(L("mac.rename") + ": " + first.name)
                        }
                        Divider()
                    }
                    HStack(alignment: .firstTextBaseline, spacing: 0) {
                        Text(L("mac.cameras")).fontWeight(.semibold)
                        Help(text: L("mac.camerasHelp"))
                        Spacer(minLength: 12)
                        VStack(alignment: .leading, spacing: 10) {
                            if cameras.isEmpty { Text(L("mac.none")).foregroundStyle(Color.quiet) }
                            ForEach($cameras) { $c in
                                Toggle(isOn: $c.on) {
                                    VStack(alignment: .leading, spacing: 2) {
                                        Text(there[c.device] ?? c.name).lineLimit(1)
                                        if there[c.device] == nil { Text(L("mac.missing")).font(.footnote).foregroundStyle(Color.quiet) }
                                    }
                                    .padding(.leading, 4)
                                }
                            }
                        }
                    }
                    Divider()
                    HStack(spacing: 0) {
                        Text(L("film.resolution")).fontWeight(.semibold)
                        Help(text: L("film.resolutionHelp"))
                        Spacer()
                        Picker(L("film.resolution"), selection: $resolution) { ForEach(Resolution.allCases) { Text(L("film.resolution.\($0.rawValue)")).tag($0) } }.labelsHidden().fixedSize()
                    }
                }
                .cardStyle()
                Button(L("film.start")) {
                    busy = true
                    problem = nil
                    Task { await film.start(wanted); busy = false }
                }
                .buttonStyle(MainButton()).disabled(busy || model.state == nil || wanted.isEmpty || wanted.contains { $0.name.isEmpty })
                Versions()
            }
        }
        .padding(24)
        .onAppear(perform: refresh)
        .onChange(of: cameras.map { Shot.known($0.device) }, initial: true) { _, names in
            for (i, n) in names.enumerated() { if let n { cameras[i].name = n } }
        }
        .onChange(of: cameras) { _, list in Choice.save(list) }
        .onReceive(NotificationCenter.default.publisher(for: AVCaptureDevice.wasConnectedNotification)) { _ in refresh() }
        .onReceive(NotificationCenter.default.publisher(for: AVCaptureDevice.wasDisconnectedNotification)) { _ in refresh() }
        .alert(L("mac.rename"), isPresented: $naming) {
            TextField(L("mac.name"), text: $name)
            Button(L("save"), action: rename)
            Button(L("cancel"), role: .cancel) {}
        } message: { Text(L("mac.renameText")) }
        .alert(L("signin.outTitle"), isPresented: $leaving) {
            Button(L("cancel"), role: .cancel) {}
            Button(L("signin.out"), role: .destructive) {
                Task {
                    film.stop()
                    do { try await model.signOut() } catch { problem = error.localizedDescription }
                }
            }
        } message: { Text(L("mac.outText")) }
    }

    private var wanted: [Filming.Wanted] { cameras.filter(\.on).map { .init(device: $0.device, name: $0.name.trimmingCharacters(in: .whitespaces)) } }

    /// The first camera carries the name of this Mac.
    private func rename() {
        let new = name.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !new.isEmpty, let device = cameras.first?.device else { return }
        Task {
            do {
                // Doggofon only knows it after it has filmed once.
                if Shot.known(device) != nil, let id = Shot.id(of: device) { try await model.api?.rename(id, new) }
                if let i = cameras.firstIndex(where: { $0.device == device }) { cameras[i].name = new }
                problem = nil
            } catch { problem = error.localizedDescription }
        }
    }

    private func refresh() {
        there = Dictionary(Device.cameras.map { ($0.uniqueID, $0.localizedName) }) { a, _ in a }
        cameras = Choice.load()
    }
}

private struct Picture: View {
    let shot: Shot
    let small: Bool
    @State private var shape: CGFloat = 16 / 9

    var body: some View {
        let width: CGFloat = small ? 210 : 432
        VStack(alignment: .leading, spacing: 6) {
            Preview(track: shot.track) { shape = $0.width / $0.height }
                .frame(width: width, height: width / shape).background(.black).clipShape(.rect(cornerRadius: 18))
            Label { Text("\(Text(shot.name).fontWeight(.semibold))  \(shot.text)") } icon: { Circle().fill(shot.fine ? Color.green : Color.sound).frame(width: 9, height: 9) }
                .font(.subheadline).lineLimit(2)
        }
        .frame(width: width, alignment: .topLeading)
    }
}

/// What this Mac films.
private struct Preview: NSViewRepresentable {
    let track: RTCVideoTrack?
    let onSize: @MainActor @Sendable (CGSize) -> Void

    func makeNSView(context: Context) -> RTCMTLNSVideoView {
        let v = RTCMTLNSVideoView()
        v.delegate = context.coordinator
        return v
    }
    func updateNSView(_ v: RTCMTLNSVideoView, context: Context) {
        context.coordinator.onSize = onSize
        if context.coordinator.track === track { return }
        context.coordinator.track?.remove(v)
        track?.add(v)
        context.coordinator.track = track
    }
    static func dismantleNSView(_ v: RTCMTLNSVideoView, coordinator: Coordinator) { coordinator.track?.remove(v) }
    func makeCoordinator() -> Coordinator { Coordinator() }
    final class Coordinator: NSObject, RTCVideoViewDelegate {
        var track: RTCVideoTrack?
        var onSize: (@MainActor @Sendable (CGSize) -> Void)?
        func videoView(_ videoView: any RTCVideoRenderer, didChangeVideoSize size: CGSize) {
            guard size.width > 0, size.height > 0, let onSize else { return }
            Task { @MainActor in onSize(size) }
        }
    }
}
