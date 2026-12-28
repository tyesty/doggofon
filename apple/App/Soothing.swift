import AVFoundation
import SwiftUI

/// Plays a recording on one camera, after asking which one when there are several.
struct PlayVoice: View {
    @Environment(Model.self) private var model
    let camera: String
    /// Beside the main button it has the same size.
    var large = false
    @State private var voices: [Voice]?
    @State private var asking = false
    @State private var recording = false
    @State private var message: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Button {
                guard let voices else { return }
                if voices.isEmpty { recording = true } else if voices.count == 1 { play(voices[0]) } else { asking = true }
            } label: {
                Label(L(voices?.isEmpty == true ? "soothe.record" : "soothe.play"), systemImage: voices?.isEmpty == true ? "mic" : "megaphone").font(large ? .heading(.headline) : .body).frame(maxWidth: .infinity, minHeight: large ? 56 : 44)
                    .background(large ? Color.card : Color.rail, in: .rect(cornerRadius: large ? 16 : 12)).contentShape(.rect)
            }
            .buttonStyle(.plain).disabled(voices == nil)
            .confirmationDialog(L("soothe.pick"), isPresented: $asking, titleVisibility: .visible) {
                ForEach(voices ?? []) { v in Button(v.name) { play(v) } }
                Button(L("cancel"), role: .cancel) {}
            }
            if let message { Text(message).font(.footnote).foregroundStyle(Color.quiet) }
        }
        .task { await load() }
        .sheet(isPresented: $recording, onDismiss: { Task { await load() } }) { RecordSheet() }
    }

    private func load() async { voices = try? await model.api?.soothe().voices }

    private func play(_ v: Voice) {
        guard let api = model.api else { return }
        Task {
            do { try await api.play(v.id, camera: camera); message = L("soothe.playing", v.name) } catch { message = error.localizedDescription }
            try? await Task.sleep(for: .seconds(4))
            message = nil
        }
    }
}

/// The recordings for the dog and whether Doggofon plays one by itself.
struct SoothingSection: View {
    @Environment(Model.self) private var model
    @State private var data: Soothe?
    @State private var problem: String?
    @State private var recording = false
    @State private var asking: Voice?
    @State private var player: AVAudioPlayer?

    var body: some View {
        Section {
            if let problem { Text(problem).listRowBackground(Color.badBack) }
            if let data {
                if data.voices.isEmpty { Text(L("soothe.none")).foregroundStyle(Color.quiet).listRowBackground(Color.card) }
                ForEach(data.voices) { v in
                    Button { listen(v) } label: {
                        HStack {
                            VStack(alignment: .leading) { Text(v.name).foregroundStyle(Color.ink); Text(duration(Int(v.seconds.rounded()))).font(.footnote).foregroundStyle(Color.quiet) }
                            Spacer()
                            Image(systemName: "play.circle")
                        }
                        .contentShape(.rect)
                    }
                    .swipeActions { Button(L("soothe.delete"), systemImage: "trash") { asking = v }.tint(.red) }
                    .contextMenu { Button(L("soothe.delete"), systemImage: "trash", role: .destructive) { asking = v } }
                    .listRowBackground(Color.card)
                }
                if !data.voices.isEmpty {
                    HStack(spacing: 0) {
                        Text(L("soothe.auto"))
                        Help(text: L("soothe.autoHelp"))
                        Spacer()
                        Picker(L("soothe.auto"), selection: Binding(get: { data.auto ? data.voice : 0 }, set: set)) {
                            Text(L("reactions.off")).tag(Int64(0))
                            ForEach(data.voices) { Text($0.name).tag($0.id) }
                        }
                        .labelsHidden()
                    }
                    .buttonStyle(.borderless).listRowBackground(Color.card)
                }
                // On a single row: on the section every row would present its own sheet.
                Button(L("soothe.record"), systemImage: "mic") { recording = true }.listRowBackground(Color.card)
                    .sheet(isPresented: $recording, onDismiss: { Task { await load() } }) { RecordSheet() }
                    .alert(L("soothe.deleteTitle", asking?.name ?? ""), isPresented: Binding(get: { asking != nil }, set: { if !$0 { asking = nil } }), presenting: asking) { v in
                        Button(L("soothe.delete"), role: .destructive) { change { try await $0.deleteVoice(v.id) } }
                        Button(L("cancel"), role: .cancel) {}
                    } message: { _ in Text(L("soothe.deleteText")) }
            }
        } header: {
            HStack(spacing: 0) { Text(L("soothe.title")); Help(text: L("soothe.help")) }.textCase(nil).task { await load() }
        }
    }

    private func load() async {
        do { data = try await model.api?.soothe(); problem = nil } catch is CancellationError {} catch { problem = error.localizedDescription }
    }

    private func change(_ what: @escaping (API) async throws -> Void) {
        guard let api = model.api else { return }
        Task {
            var failure: String?
            do { try await what(api) } catch { failure = error.localizedDescription }
            await load()
            if let failure { problem = failure }
        }
    }

    private func set(_ voice: Int64) {
        let keep = data?.voice ?? 0
        data?.auto = voice != 0
        if voice != 0 { data?.voice = voice }
        change { try await $0.setSoothe(auto: voice != 0, voice: voice != 0 ? voice : keep) }
    }

    private func listen(_ v: Voice) {
        guard let api = model.api else { return }
        Task {
            do {
                if !Filming.shared.on { Peer.audio(recording: false) }
                try AVAudioSession.sharedInstance().setActive(true)
                player = try AVAudioPlayer(data: try await api.voice(v.id), fileTypeHint: AVFileType.m4a.rawValue)
                player?.play()
            } catch { problem = error.localizedDescription }
        }
    }
}

/// Records a voice and saves it under a name.
struct RecordSheet: View {
    @Environment(Model.self) private var model
    @Environment(\.dismiss) private var dismiss
    @State private var recorder: AVAudioRecorder?
    @State private var player: AVAudioPlayer?
    @State private var began: Date?
    @State private var ready = false
    @State private var name = ""
    @State private var saving = false
    @State private var problem: String?

    private static let most = 60.0
    private let file = FileManager.default.temporaryDirectory.appending(path: "voice.m4a")

    var body: some View {
        NavigationStack {
            VStack(spacing: 20) {
                if let problem { Notice(text: problem) }
                Text(L("soothe.recordHint")).foregroundStyle(Color.quiet).frame(maxWidth: .infinity, alignment: .leading)
                if let began {
                    Text(began, style: .timer).font(.system(size: 44, weight: .bold)).monospacedDigit()
                    Button { stop() } label: { Label(L("soothe.stop"), systemImage: "stop.fill") }.buttonStyle(MainButton())
                } else if ready {
                    HStack {
                        Button(L("soothe.listen"), systemImage: "play.fill") { play() }
                        Button(L("soothe.again"), systemImage: "arrow.counterclockwise") { start() }
                    }
                    .buttonStyle(.bordered).controlSize(.large)
                    TextField(L("soothe.namePlaceholder"), text: $name).padding(14).background(Color.card, in: .rect(cornerRadius: 14)).accessibilityLabel(L("soothe.name"))
                } else {
                    Button { start() } label: { Label(L("soothe.record"), systemImage: "mic.fill") }.buttonStyle(MainButton())
                }
                Spacer()
            }
            .padding(16).background(Color.paper)
            .navigationTitle(L("soothe.title")).navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button(L("cancel")) { dismiss() } }
                ToolbarItem(placement: .confirmationAction) { Button(L("save"), action: save).disabled(!ready || saving || name.trimmingCharacters(in: .whitespaces).isEmpty) }
            }
        }
        .task(id: began) {
            guard began != nil else { return }
            try? await Task.sleep(for: .seconds(Self.most))
            if !Task.isCancelled { stop() }
        }
        .onDisappear {
            recorder?.stop()
            player?.stop()
            try? FileManager.default.removeItem(at: file)
        }
    }

    private func start() {
        player?.stop()
        problem = nil
        Task {
            guard await AVCaptureDevice.requestAccess(for: .audio) else { return problem = L("error.no_microphone") }
            do {
                Peer.audio(recording: true)
                try AVAudioSession.sharedInstance().setActive(true)
                let r = try AVAudioRecorder(url: file, settings: [AVFormatIDKey: kAudioFormatMPEG4AAC, AVSampleRateKey: 44100, AVNumberOfChannelsKey: 1])
                guard r.record() else { return problem = L("error.bad_voice") }
                recorder = r
                ready = false
                began = .now
            } catch { problem = error.localizedDescription }
        }
    }

    private func stop() {
        recorder?.stop()
        recorder = nil
        began = nil
        ready = true
    }

    private func play() {
        player = try? AVAudioPlayer(contentsOf: file)
        player?.play()
    }

    private func save() {
        guard let api = model.api else { return }
        saving = true
        Task {
            defer { saving = false }
            do { try await api.addVoice(name: name.trimmingCharacters(in: .whitespaces), file: file); dismiss() } catch { problem = error.localizedDescription }
        }
    }
}
