import SwiftUI

/// Turns a camera as long as an arrow is held. It lies on the picture.
struct Pad: View {
    @Environment(Model.self) private var model
    let camera: String
    @State private var open = false
    @State private var turning: Task<Void, Never>?
    @State private var problem: String?

    /// One call turns the camera for a little more than a second, so it stops soon without us.
    private static let speed = 0.5, again = Duration.milliseconds(500)

    var body: some View {
        ZStack {
            Color.clear
            if let problem {
                Text(problem).font(.footnote).foregroundStyle(.white).padding(10).background(.black.opacity(0.6), in: .rect(cornerRadius: 12)).padding(.horizontal, 60)
                    .frame(maxHeight: .infinity, alignment: .top).padding(.top, 8)
            }
        }
        .overlay(alignment: .bottomLeading) {
            Button { open.toggle() } label: { Image(systemName: "arrow.up.and.down.and.arrow.left.and.right").frame(width: 44, height: 44) }
                .foregroundStyle(.white).background(open ? Color.sound : .black.opacity(0.5), in: .circle).padding(8)
                .accessibilityLabel(L("steer.pad")).accessibilityAddTraits(open ? .isSelected : [])
        }
        .overlay(alignment: .bottomTrailing) {
            if open {
                VStack(spacing: 4) {
                    arrow("chevron.up", "steer.up", 0, 1)
                    HStack(spacing: 52) {
                        arrow("chevron.left", "steer.left", -1, 0)
                        arrow("chevron.right", "steer.right", 1, 0)
                    }
                    arrow("chevron.down", "steer.down", 0, -1)
                }
                .padding(8)
            }
        }
        // It is about one press of an arrow, so it does not stay.
        .task(id: problem) {
            guard problem != nil, (try? await Task.sleep(for: .seconds(6))) != nil else { return }
            problem = nil
        }
        .onDisappear(perform: stop)
    }

    private func arrow(_ symbol: String, _ name: String, _ pan: Double, _ tilt: Double) -> some View {
        Arrow(symbol: symbol) { $0 ? start(pan, tilt) : stop() }
            .accessibilityElement().accessibilityLabel(L(name)).accessibilityAddTraits(.isButton)
            .accessibilityAction { start(pan, tilt); Task { try? await Task.sleep(for: .milliseconds(300)); stop() } }
    }

    private func start(_ pan: Double, _ tilt: Double) {
        guard let api = model.api else { return }
        let before = turning
        before?.cancel()
        problem = nil
        turning = Task {
            await before?.value
            // At least once, because a short tap is over before this begins. The server makes a step of it.
            repeat {
                // On its own, because a cancelled request might still arrive after the stop.
                let move = Task { try await api.move(camera, pan: pan * Self.speed, tilt: tilt * Self.speed) }
                do { try await move.value } catch { problem = error.localizedDescription; break }
                try? await Task.sleep(for: Self.again)
            } while !Task.isCancelled
            _ = await Task { try? await api.stop(camera) }.value
        }
    }

    private func stop() { turning?.cancel() }
}

/// Reports when a finger comes down and goes up again.
private struct Arrow: View {
    let symbol: String
    let held: (Bool) -> Void
    @GestureState private var down = false
    @State private var told = false

    var body: some View {
        Image(systemName: symbol).font(.title3.weight(.semibold)).foregroundStyle(.white).frame(width: 44, height: 44)
            .background(down ? Color.sound : .black.opacity(0.5), in: .circle).contentShape(.circle)
            // A short tap begins and ends between two updates of the view, so the gesture itself reports it.
            .highPriorityGesture(DragGesture(minimumDistance: 0).updating($down) { _, s, _ in s = true }.onChanged { _ in tell(true) }.onEnded { _ in tell(true); tell(false) })
            // The gesture state also goes back when the system takes the touch away.
            .onChange(of: down) { if !down { tell(false) } }
            .onDisappear { tell(false) }
    }

    private func tell(_ on: Bool) {
        guard on != told else { return }
        told = on
        held(on)
    }
}

/// Where a camera can look, and whether it follows the dog.
struct PlacesRow: View {
    @Environment(Model.self) private var model
    let camera: String
    let steer: Camera.Steering
    @State private var places: [Place]?
    @State private var problem: String?
    @State private var naming = false
    @State private var name = ""
    @State private var editing = false

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            if let until = steer.testUntil {
                HStack(spacing: 12) {
                    Text(L("steer.testing", clock(until))).font(.subheadline).frame(maxWidth: .infinity, alignment: .leading)
                    chip(L("steer.testEnd")) { run { try await $0.setTest(camera, false) } }
                }
                .padding(.leading, 14).padding(6).background(Color.rail, in: .rect(cornerRadius: 22))
            }
            Flow {
                HStack(spacing: 0) {
                    chip(L("steer.follow"), "pawprint", on: steer.follow) { run { try await $0.setFollow(camera, !steer.follow) } }
                        .accessibilityAddTraits(steer.follow ? .isSelected : [])
                    Help(text: L("steer.followHelp") + "\n\n" + L("steer.testHelp"), action: L("steer.test")) { run { try await $0.setTest(camera, true) } }
                }
                ForEach(places ?? []) { p in
                    chip(p.name) { run { try await $0.go(camera, to: p) } }
                }
                if places != nil { chip(L("steer.save"), "plus") { name = ""; naming = true } }
                if places?.isEmpty == false { chip(L("steer.edit"), "pencil") { editing = true } }
            }
            if let problem { Text(problem).font(.footnote).foregroundStyle(Color.quiet) }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .task { await load() }
        .alert(L("steer.save"), isPresented: $naming) {
            TextField(L("steer.placeholder"), text: $name)
            Button(L("cancel"), role: .cancel) {}
            Button(L("steer.save")) { let n = name; run(reload: true) { try await $0.savePlace(camera, name: n) } }
        } message: { Text(L("steer.saveHere")) }
        .sheet(isPresented: $editing) { PlacesSheet(camera: camera, places: $places) }
    }

    private func chip(_ text: String, _ symbol: String? = nil, on: Bool = false, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack(spacing: 6) {
                if let symbol { Image(systemName: symbol) }
                Text(text).fontWeight(.semibold)
            }
            .font(.subheadline).padding(.horizontal, 14).frame(minHeight: 44).background(on ? Color.rail : Color.card, in: .capsule)
            .overlay { if on { Capsule().strokeBorder(Color.ink) } }
        }
        .buttonStyle(.plain)
    }

    private func load() async {
        guard steer.places, let api = model.api else { return }
        do { places = try await api.places(camera) } catch is CancellationError {} catch { problem = error.localizedDescription }
    }

    private func run(reload: Bool = false, _ what: @escaping @Sendable (API) async throws -> Void) {
        guard let api = model.api else { return }
        problem = nil
        Task {
            do { try await what(api) } catch { problem = error.localizedDescription }
            if reload { await load() }
        }
    }
}

/// The stored places, to remove those that are no longer needed.
private struct PlacesSheet: View {
    @Environment(Model.self) private var model
    @Environment(\.dismiss) private var dismiss
    let camera: String
    @Binding var places: [Place]?
    @State private var removing: Place?
    @State private var problem: String?

    var body: some View {
        NavigationStack {
            List {
                if let problem { Notice(text: problem) }
                ForEach(places ?? []) { p in
                    HStack {
                        Text(p.name).frame(maxWidth: .infinity, alignment: .leading)
                        Button { removing = p } label: { Image(systemName: "trash").frame(width: 44, height: 44) }
                            .buttonStyle(.borderless).accessibilityLabel(L("steer.removeTitle", p.name))
                    }
                }
            }
            .navigationTitle(L("steer.places")).navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button(L("done")) { dismiss() } } }
            .alert(L("steer.removeTitle", removing?.name ?? ""), isPresented: Binding(get: { removing != nil }, set: { if !$0 { removing = nil } }), presenting: removing) { p in
                Button(L("steer.remove"), role: .destructive) { remove(p) }
                Button(L("cancel"), role: .cancel) {}
            } message: { _ in Text(L("steer.removeText")) }
        }
        .presentationDetents([.medium, .large])
    }

    private func remove(_ place: Place) {
        guard let api = model.api else { return }
        problem = nil
        Task {
            do {
                try await api.removePlace(camera, place)
                places = try await api.places(camera)
                if places?.isEmpty == true { dismiss() }
            } catch { problem = error.localizedDescription }
        }
    }
}
