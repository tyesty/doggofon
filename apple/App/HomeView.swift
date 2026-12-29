import SwiftUI

struct HomeView: View {
    @Environment(Model.self) private var model
    @State private var problem: String?
    @State private var busy = false
    @State private var pick: String?
    @State private var last: SessionRow?

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(spacing: 16) {
                    if model.pushOff {
                        Button { UIApplication.shared.open(URL(string: UIApplication.openNotificationSettingsURLString)!) } label: { Notice(text: L("push.off")) }.buttonStyle(.plain)
                    }
                    if let why = model.relayProblem {
                        Button { Task { await model.introduce() } } label: { Notice(text: L("push.relay", why)) }.buttonStyle(.plain)
                    }
                    if let f = model.failure { Notice(text: f.localizedDescription) }
                    if let problem { Notice(text: problem) }
                    if let s = model.state { content(s) } else if model.failure == nil { ProgressView().padding(60) }
                }
                .padding(.horizontal, 16).padding(.bottom, 24).frame(maxWidth: 700).frame(maxWidth: .infinity)
            }
            .background(Color.paper).page("Doggofon")
            .toolbar { NavigationLink { SettingsView() } label: { 
                Image(systemName: "gearshape").overlay(alignment: .topTrailing) {
                    if Release.update(model.state) != nil { Circle().fill(Color.sound).frame(width: 9, height: 9).offset(x: 3, y: -3) }
                }
            }.accessibilityLabel(L("settings.title")).accessibilityValue(Release.update(model.state) == nil ? "" : L("version.new")) }
            .task(id: model.state?.session?.id) {
                pick = nil
                last = try? await model.api?.sessions(archived: false).first { $0.end != nil }
            }
        }
    }

    @ViewBuilder private func content(_ s: LiveState) -> some View {
        if s.cameras.isEmpty {
            ContentUnavailableView(L("home.noCameras"), systemImage: "video.slash", description: Text(L("home.noCamerasText")))
        } else {
            VStack(alignment: .leading, spacing: 4) {
                Headline(text: s.session == nil ? L("home.together") : s.mood.text)
                if s.session == nil { Text(L("home.togetherText")).foregroundStyle(Color.quiet) }
                if let run = s.session {
                    Text("\(L("home.sinceMood", duration(Int(s.now.timeIntervalSince(s.mood.since))))), \(L("home.aloneSince", clock(run.start)))").font(.body).foregroundStyle(Color.quiet).monospacedDigit()
                    if run.target > 0 {
                        let left = run.target - Int(s.now.timeIntervalSince(run.start))
                        Text(left > 0 ? L("training.left", duration(left), duration(run.target)) : L("training.done", duration(run.target))).foregroundStyle(Color.quiet).monospacedDigit()
                    }
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            LiveBoard(state: s, pick: $pick).id(s.session?.id)
            if let run = s.session { SoFar(id: run.id, now: s.now) }
            HStack(alignment: .top, spacing: 12) {
                // The voice comes from where the dog is, or else from any device that can play it.
                if let c = s.shown(pick), let o = c.speaker ? c : s.cameras.first(where: \.speaker) { PlayVoice(camera: o.id, large: true).id(o.id) }
                Button { toggle(alone: s.session == nil) } label: {
                    Label(L(s.session == nil ? "home.start" : "home.stop"), systemImage: s.session == nil ? "door.left.hand.closed" : "door.left.hand.open")
                }
                .buttonStyle(MainButton()).disabled(busy)
            }
            if s.session == nil, let last {
                Button { model.open(session: last.id) } label: {
                    HStack {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(L("home.last")).font(.subheadline).foregroundStyle(Color.quiet)
                            Text(last.name.isEmpty ? day(last.start) : last.name).font(.headline)
                            Text((last.name.isEmpty ? "" : day(last.start) + ", ") + "\(clock(last.start)) – \(last.end.map { clock($0) } ?? "")").font(.subheadline).foregroundStyle(Color.quiet)
                        }
                        Spacer()
                        Image(systemName: "chevron.right").foregroundStyle(Color.quiet)
                    }
                    .cardStyle()
                }
                .buttonStyle(.plain)
            }
        }
    }

    private func toggle(alone: Bool) {
        guard let api = model.api else { return }
        busy = true
        problem = nil
        Task {
            defer { busy = false }
            do {
                let s = try await api.setAlone(alone)
                if !alone { model.open(session: s.id) }
            } catch { problem = error.localizedDescription }
        }
    }
}

/// Gets smaller until it fits on one line. Only what is still too long then takes a second one.
private struct Headline: View {
    let text: String
    @ScaledMetric(relativeTo: .largeTitle) private var full: CGFloat = 32

    var body: some View {
        ViewThatFits(in: .horizontal) {
            ForEach([1, 0.94, 0.88, 0.82, 0.76, 0.7], id: \.self) { line($0).lineLimit(1).fixedSize() }
            line(0.8).fixedSize(horizontal: false, vertical: true)
        }
    }

    private func line(_ share: CGFloat) -> some View { Text(text).font(.system(size: full * share, weight: .heavy, design: .rounded)) }
}

/// The running time in one strip.
private struct SoFar: View {
    @Environment(Model.self) private var model
    let id: Int64
    let now: Date
    @State private var data: SessionDetail?
    var body: some View {
        Group {
            if let data {
                let n = data.summary.sounds.episodes
                Button { model.open(session: id) } label: {
                    VStack(spacing: 8) {
                        Band(session: data, end: now, height: 26)
                        HStack { Text(clock(data.start)); Spacer(); Text(n == 0 ? L("home.noSound") : L("home.sounds", "\(n)")); Spacer(); Text(L("home.now")) }.font(.subheadline).foregroundStyle(Color.quiet).monospacedDigit()
                    }
                    .contentShape(.rect)
                }
                .buttonStyle(.plain)
            } else {
                // Something has to be there, or the task below never starts.
                Color.clear.frame(height: 54)
            }
        }
        .task(id: id) {
            while !Task.isCancelled {
                if let d = try? await model.api?.session(id) { data = d }
                try? await Task.sleep(for: .seconds(5))
            }
        }
    }
}

extension Camera {
    /// Nothing comes from it at all.
    var off: Bool { !picture && !sound }

    /// What it notices right now, in words and color.
    @MainActor var status: (String, Color) {
        if off { return (L(lost == true ? "status.lost" : "status.unknown"), .gap) }
        if !heard.isEmpty { return (heardName, .sound) }
        if !picture { return (L("status.blind"), .gap) }
        if !sound { return (L("status.deaf"), .gap) }
        return (L("status." + activity), ["moving", "motion"].contains(activity) ? .motion : activity == "resting" ? .calm : .gap)
    }
}

/// How full a filming device is; nothing for cameras that do not say it.
struct BatteryLabel: View {
    let camera: Camera
    /// Small and on a plate of its own, to lie on a picture.
    var onPicture = false

    var body: some View {
        if let b = camera.battery {
            HStack(spacing: 4) {
                Image(systemName: b.charging ? "battery.100percent.bolt" : "battery.\(b.level > 87 ? 100 : b.level > 62 ? 75 : b.level > 37 ? 50 : b.level > 12 ? 25 : 0)percent")
                Text("\(b.level) %").monospacedDigit()
            }
            .font((onPicture ? Font.caption2 : .subheadline).weight(b.low || onPicture ? .semibold : .regular)).foregroundStyle(b.low ? Color.ink : onPicture ? .white : .quiet).fixedSize()
            .padding(.horizontal, onPicture ? 6 : b.low ? 8 : 0).padding(.vertical, b.low || onPicture ? 2 : 0).background(b.low ? Color.badBack : onPicture ? .black.opacity(0.65) : .clear, in: .capsule)
            .accessibilityElement(children: .ignore).accessibilityLabel(L(b.charging ? "status.charging" : b.low ? "status.batteryLow" : "status.battery", "\(b.level) %"))
        }
    }
}

struct CameraCard: View {
    let camera: Camera
    @Environment(Model.self) private var model
    @State private var watching = false
    @State private var muted = true
    @State private var naming = false
    @State private var name = ""
    @State private var problem: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            if let problem { Notice(text: problem) }
            HStack {
                Text(camera.name).font(.headline)
                Button { name = camera.name; problem = nil; naming = true } label: { Image(systemName: "pencil").frame(minWidth: 44, minHeight: 32).contentShape(.rect) }
                    .buttonStyle(.plain).foregroundStyle(Color.quiet).accessibilityLabel(L("camera.rename"))
                BatteryLabel(camera: camera)
                Spacer()
                Label { Text(camera.status.0).font(.subheadline.weight(.semibold)) } icon: { Circle().fill(camera.status.1).frame(width: 10, height: 10) }
            }
            if camera.picture, !camera.dog { Text(L("status.noDog")).font(.subheadline).foregroundStyle(Color.quiet) }
            if !camera.otherNames.isEmpty {
                Label { Text(camera.otherNames.formatted(.list(type: .and))) } icon: { Circle().fill(Color.other).frame(width: 8, height: 8) }.font(.subheadline).foregroundStyle(Color.quiet)
            }
            if watching { LiveView(camera: camera.id, muted: $muted, steer: camera.steer != nil) }
            meter(L("status.level"), value: camera.sound ? (camera.level + 70) / 65 : 0, tone: .sound)
            meter(L("status.motion"), value: camera.picture ? camera.motion : 0, tone: .motion)
            Button { watching.toggle() } label: {
                Label(L(watching ? "status.hide" : "status.watch"), systemImage: watching ? "eye.slash" : "eye").frame(maxWidth: .infinity, minHeight: 32)
            }
            .buttonStyle(.bordered).disabled(!camera.picture && !watching)
            if camera.speaker { PlayVoice(camera: camera.id) }
        }
        .cardStyle()
        .alert(L("camera.rename"), isPresented: $naming) {
            TextField(L("film.name"), text: $name)
            Button(L("cancel"), role: .cancel) {}
            Button(L("save")) { Task { do { try await model.api?.rename(camera.id, name) } catch { problem = error.localizedDescription } } }
        }
    }

    private func meter(_ name: String, value: Double, tone: Color) -> some View {
        HStack {
            Text(name).font(.footnote).foregroundStyle(Color.quiet).frame(width: 84, alignment: .leading)
            GeometryReader { g in
                Capsule().fill(Color.rail).overlay(alignment: .leading) { Capsule().fill(tone).frame(width: g.size.width * min(1, max(0, value))) }
            }
            .frame(height: 6).animation(.linear(duration: 0.4), value: value)
        }
        .accessibilityHidden(true)
    }
}
