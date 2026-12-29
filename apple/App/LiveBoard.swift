import SwiftUI

extension LiveState {
    /// The picked camera, else the one on which something is happening.
    func shown(_ pick: String?) -> Camera? {
        cameras.first { $0.id == pick } ?? cameras.first { $0.id == focus } ?? cameras.first { $0.picture && $0.dog } ?? cameras.first(where: \.picture) ?? cameras.first
    }
}

/// The live picture: the camera where something happens, several at once, or one that was picked.
struct LiveBoard: View {
    let state: LiveState
    @Binding var pick: String?
    /// How people like to look is kept on this device; a single camera is only for the moment.
    @AppStorage("live.grid") private var grid = false
    /// The hidden cameras and not the shown ones, so that a new camera shows up by itself.
    @AppStorage("live.hidden") private var hiddenList = ""
    @AppStorage("live.direct") private var direct = false
    @State private var wanted = false
    @State private var muted = true

    private var several: Bool { state.cameras.count > 1 }
    private var tiled: Bool { grid && several && pick == nil }
    private var hidden: Set<String> { Set(hiddenList.split(separator: " ").map(String.init)) }

    var body: some View {
        if let c = state.shown(pick) {
            let any = tiled ? state.cameras.contains(where: \.picture) : c.picture
            // While somebody is at home the picture waits to be asked for, unless it is wanted at once.
            if any, state.session != nil || wanted || direct {
                if tiled { tiles(focus: c.id) } else {
                    Stage(camera: c, named: several, muted: $muted)
                    if let steer = c.steer { PlacesRow(camera: c.id, steer: steer).id(c.id) }
                    if c.treat == true { TreatButton(camera: c).id("treat-" + c.id) }
                }
            } else if any {
                Button { wanted = true } label: {
                    RoundedRectangle(cornerRadius: 26).fill(Color.card).aspectRatio(16 / 9, contentMode: .fit)
                        .overlay { Label(L("status.watch"), systemImage: "eye").font(.headline) }
                }
                .buttonStyle(.plain)
            } else { missing(tiled ? nil : c) }
            if several {
                HStack(spacing: 8) {
                    mode("status.auto", "sparkles", on: !tiled && pick == nil) { grid = false; pick = nil }
                    mode("status.grid", "square.grid.2x2", on: tiled) { grid = true; pick = nil }
                }
            }
            chips
            if state.cameras.contains(where: \.picture), !state.cameras.contains(where: \.dog) {
                Text(L("status.noDog")).font(.subheadline).foregroundStyle(Color.quiet).frame(maxWidth: .infinity, alignment: .leading)
            }
        }
    }

    /// Says why there is nothing to see.
    private func missing(_ one: Camera?) -> some View {
        let none = state.cameras.allSatisfy(\.off)
        return VStack(spacing: 8) {
            Image(systemName: "video.slash").font(.title).foregroundStyle(Color.quiet)
            Text(none ? L("status.noneConnected") : one.map { $0.off ? L("status.notConnected", $0.name) : L("status.soundOnly") } ?? L("status.soundOnly")).font(.title3.bold())
            if none { Text(L("status.noneConnectedText")).font(.subheadline).foregroundStyle(Color.quiet) }
        }
        .multilineTextAlignment(.center).padding(20)
        .frame(maxWidth: .infinity, minHeight: 200).background(Color.rail, in: .rect(cornerRadius: 26)).accessibilityElement(children: .combine)
    }

    @ViewBuilder private func tiles(focus: String) -> some View {
        let list = state.cameras.filter { !hidden.contains($0.id) }
        if list.isEmpty {
            Text(L("status.gridEmpty")).foregroundStyle(Color.quiet).frame(maxWidth: .infinity, alignment: .leading)
        } else {
            LazyVGrid(columns: Array(repeating: GridItem(.flexible(), spacing: 10), count: list.count > 2 ? 2 : 1), spacing: 10) {
                ForEach(list) { c in
                    Button { pick = c.id } label: {
                        Group {
                            if c.picture { LiveView(camera: c.id, corner: 18, muted: .constant(true), plain: true) } else {
                                Color.black.aspectRatio(16 / 9, contentMode: .fit).overlay { Text(c.status.0).foregroundStyle(.white) }.clipShape(.rect(cornerRadius: 18))
                            }
                        }
                        .overlay(alignment: .topLeading) { NameTag(name: c.name, tone: c.status.1) }
                        .overlay { if c.id == focus, list.count > 1 { RoundedRectangle(cornerRadius: 18).strokeBorder(Color.motion, lineWidth: 3) } }
                        .contentShape(.rect)
                    }
                    .buttonStyle(.plain).accessibilityLabel(L("status.enlarge", c.name))
                }
            }
        }
    }

    private func mode(_ key: String, _ symbol: String, on: Bool, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Label(L(key), systemImage: symbol).font(.subheadline.weight(.semibold)).frame(maxWidth: .infinity, minHeight: 44)
                .background(on ? Color.rail : Color.card, in: .rect(cornerRadius: 14))
                .overlay { if on { RoundedRectangle(cornerRadius: 14).strokeBorder(Color.ink) } }
        }
        .buttonStyle(.plain).accessibilityAddTraits(on ? .isSelected : [])
    }

    private var chips: some View {
        Flow {
            ForEach(state.cameras) { o in
                // With several pictures a camera is shown or hidden, otherwise it becomes the large one.
                let on = several && (tiled ? !hidden.contains(o.id) : o.id == pick)
                Button { if tiled { toggle(o.id) } else { pick = o.id } } label: {
                    HStack(spacing: 8) {
                        if tiled, on { Image(systemName: "checkmark").font(.caption.weight(.bold)) } else { Circle().fill(o.status.1).frame(width: 10, height: 10) }
                        Text(o.name).fontWeight(.semibold)
                        Text(o.status.0).foregroundStyle(Color.quiet)
                        BatteryLabel(camera: o)
                    }
                    .font(.subheadline).padding(.horizontal, 14).frame(minHeight: 44)
                    .background(on ? Color.rail : Color.card, in: .capsule)
                }
                .buttonStyle(.plain).accessibilityAddTraits(on ? .isSelected : [])
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func toggle(_ id: String) { hiddenList = hidden.symmetricDifference([id]).sorted().joined(separator: " ") }
}

private struct NameTag: View {
    let name: String
    let tone: Color
    var body: some View {
        HStack(spacing: 6) { Circle().fill(tone).stroke(.white.opacity(0.7), lineWidth: 1).frame(width: 9, height: 9); Text(name).lineLimit(1) }
            .font(.footnote.weight(.semibold)).foregroundStyle(.white).padding(.horizontal, 10).padding(.vertical, 5).background(.black.opacity(0.6), in: .capsule).padding(9)
    }
}

/// One large picture. When the camera changes, the old picture stays until the new one is there.
private struct Stage: View {
    let camera: Camera
    let named: Bool
    @Binding var muted: Bool
    @State private var front: Camera?

    var body: some View {
        let old = front ?? camera
        ZStack {
            ForEach(old.id == camera.id ? [camera] : [camera, old]) { c in
                let waiting = c.id != old.id
                LiveView(camera: c.id, corner: 26, muted: waiting ? .constant(true) : $muted, steer: c.steer != nil) { if c.id == camera.id { front = c } }
                    .overlay(alignment: .topLeading) { if named { NameTag(name: c.name, tone: c.status.1).allowsHitTesting(false) } }
                    .opacity(waiting ? 0 : 1).allowsHitTesting(!waiting).accessibilityHidden(waiting)
            }
        }
        .onAppear { if front == nil { front = camera } }
    }
}

/// Live picture and sound of one camera; reconnects by itself.
struct LiveView: View {
    @Environment(Model.self) private var model
    @Environment(\.scenePhase) private var phase
    let camera: String
    var corner: CGFloat = 12
    @Binding var muted: Bool
    /// Shows the arrows that turn the camera.
    var steer = false
    /// Only the picture, for small tiles.
    var plain = false
    /// The first picture is there; the connection alone does not show anything yet.
    var onPicture: () -> Void = {}
    /// The frame takes the shape of the picture, so that nothing is cut off.
    @State private var shape: CGFloat = 16 / 9
    @State private var peer: Peer?
    @State private var status = Peer.Status.connecting
    @State private var attempt = 0
    @State private var spot = Spot()
    @State private var frame = CGSize(width: 1, height: 1)
    @State private var pinched: CGFloat?
    @State private var dragged = CGSize.zero

    var body: some View {
        VideoView(track: peer?.remoteVideo, onSize: { shape = $0.width / $0.height; onPicture() })
            .scaleEffect(spot.scale).offset(x: spot.x * frame.width, y: spot.y * frame.height)
            .aspectRatio(plain ? 16 / 9 : shape, contentMode: .fit).frame(maxHeight: 460)
            .onGeometryChange(for: CGSize.self) { $0.size } action: { if $0.width > 0, $0.height > 0 { frame = $0 } }
            .frame(maxWidth: .infinity).background(.black)
            .overlay { if status != .live { ProgressView(plain ? "" : L("status.connecting")).tint(.white).foregroundStyle(.white) } }
            .contentShape(.rect)
            .gesture(double, isEnabled: !plain && status == .live)
            .simultaneousGesture(pinch, isEnabled: !plain && status == .live)
            // Only then, so that otherwise one finger still scrolls the page.
            .highPriorityGesture(drag, isEnabled: spot.scale > 1)
            .overlay { if steer, !plain, status == .live { Pad(camera: camera) } }
            .overlay(alignment: .bottomLeading) { if !plain, status == .live { zoomButtons.padding(.leading, steer ? 52 : 0) } }
            .overlay(alignment: .topTrailing) {
                if !plain {
                    Button { muted.toggle() } label: { Image(systemName: muted ? "speaker.slash.fill" : "speaker.wave.2.fill").frame(width: 44, height: 44) }
                        .foregroundStyle(.white).background(.black.opacity(0.5), in: .circle).padding(8).accessibilityLabel(L(muted ? "status.listen" : "status.mute"))
                }
            }
            .clipShape(.rect(cornerRadius: corner))
            .onChange(of: muted) { peer?.muted = muted }
            .task(id: "\(attempt)-\(phase == .background)-\(Filming.shared.on)") {
                close()
                guard phase != .background, !Filming.shared.on, let api = model.api else { return }
                if attempt > 0 { try? await Task.sleep(for: .seconds(2)) }
                if Task.isCancelled { return }
                Peer.audio(recording: false)
                let p = Peer(Peer.viewing)
                p.onStatus = { s in
                    status = s
                    if s == .lost { attempt += 1 }
                }
                peer = p
                do {
                    try await p.watch(camera, api: api)
                    p.muted = muted
                } catch { if !Task.isCancelled { attempt += 1 } }
            }
            .onDisappear(perform: close)
    }

    private func close() {
        peer?.close()
        peer = nil
        status = .connecting
    }

    private var zoomButtons: some View {
        HStack(spacing: 0) {
            zoomButton("plus.magnifyingglass", "status.zoomIn", 1.6).disabled(spot.scale >= Spot.most)
            if spot.scale > 1 { zoomButton("minus.magnifyingglass", "status.zoomOut", 1 / 1.6) }
        }
    }

    private func zoomButton(_ symbol: String, _ key: String, _ factor: CGFloat) -> some View {
        Button { withAnimation(.snappy) { spot.zoom(factor, around: .zero) } } label: { Image(systemName: symbol).frame(width: 44, height: 44) }
            .foregroundStyle(.white).background(.black.opacity(0.5), in: .circle).padding(.leading, 8).padding(.bottom, 8).accessibilityLabel(L(key))
    }

    /// A point of the frame, measured from its middle in shares of its size.
    private func share(_ p: CGPoint) -> CGPoint { CGPoint(x: p.x / frame.width - 0.5, y: p.y / frame.height - 0.5) }

    private var double: some Gesture {
        SpatialTapGesture(count: 2).onEnded { v in withAnimation(.snappy) { if spot.scale > 1 { spot = Spot() } else { spot.zoom(2.5, around: share(v.location)) } } }
    }

    private var pinch: some Gesture {
        MagnifyGesture(minimumScaleDelta: 0.02)
            .onChanged { v in
                spot.zoom(v.magnification / (pinched ?? 1), around: CGPoint(x: v.startAnchor.x - 0.5, y: v.startAnchor.y - 0.5))
                pinched = v.magnification
            }
            .onEnded { _ in pinched = nil }
    }

    private var drag: some Gesture {
        DragGesture(minimumDistance: 4)
            .onChanged { v in
                spot.move(CGSize(width: (v.translation.width - dragged.width) / frame.width, height: (v.translation.height - dragged.height) / frame.height))
                dragged = v.translation
            }
            .onEnded { _ in dragged = .zero }
    }
}

/// Position of the enlarged picture; x and y are shares of its frame.
struct Spot: Equatable {
    static let most: CGFloat = 5
    var scale: CGFloat = 1, x: CGFloat = 0, y: CGFloat = 0

    /// Enlarges, and a point of the frame stays where it is.
    mutating func zoom(_ factor: CGFloat, around p: CGPoint) {
        let next = min(Self.most, max(1, scale * factor))
        (x, y) = (p.x - (p.x - x) / scale * next, p.y - (p.y - y) / scale * next)
        scale = next
        settle()
    }

    mutating func move(_ by: CGSize) { x += by.width; y += by.height; settle() }

    /// The edge of the picture never comes into the frame.
    private mutating func settle() {
        let limit = (scale - 1) / 2
        (x, y) = (min(limit, max(-limit, x)), min(limit, max(-limit, y)))
    }
}
