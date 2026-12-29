import SwiftUI

extension LiveState {
    /// The picked camera, else the one on which something is happening.
    func shown(_ pick: String?) -> Camera? {
        here.first { $0.id == pick } ?? cameras.first { $0.id == focus } ?? cameras.first { $0.picture && $0.dog } ?? cameras.first(where: \.picture) ?? here.first ?? cameras.first
    }

    /// Those that show something, or did until just now.
    var here: [Camera] { cameras.filter { !$0.off || $0.lost == true } }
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

    private var several: Bool { state.here.count > 1 }
    /// One that is switched off cannot be chosen, so it does not stay chosen either.
    private var single: String? { several ? state.here.first { $0.id == pick }?.id : nil }
    private var tiled: Bool { grid && several && single == nil }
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
            if several { strip(pictures: any && (state.session != nil || wanted || direct)) } else if let c = state.here.first { only(c) }
            Away(cameras: state.cameras.filter { c in !state.here.contains { $0.id == c.id } }, all: state.here.isEmpty, only: state.cameras.count == 1)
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
        let list = state.here.filter { !hidden.contains($0.id) }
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

    /// Chooses what the large picture shows. The row goes on beyond the edge and can be swiped.
    private func strip(pictures: Bool) -> some View {
        ScrollView(.horizontal) {
            HStack(alignment: .top, spacing: 8) {
                choice(L("status.auto"), on: !tiled && single == nil) { grid = false; pick = nil } picture: { symbol("sparkles") } state: { Text(L("status.autoText")) }
                ForEach(state.here) { c in
                    // With several pictures a camera is shown or hidden, otherwise it becomes the large one.
                    let on = tiled ? !hidden.contains(c.id) : c.id == single
                    choice(c.name, on: on) { if tiled { toggle(c.id) } else { pick = c.id } } picture: {
                        Small(camera: pictures && c.picture ? c.id : nil, lost: c.lost == true)
                            .overlay(alignment: .topLeading) {
                                if tiled, on { Image(systemName: "checkmark").font(.caption2.weight(.bold)).foregroundStyle(Color.paper).frame(width: 22, height: 22).background(Color.ink, in: .circle).padding(5) }
                            }
                            .overlay(alignment: .bottomTrailing) { BatteryLabel(camera: c, onPicture: true).padding(5) }
                    } state: { StateLine(camera: c) }
                }
                choice(L("status.grid"), on: tiled) { grid = true; pick = nil } picture: { symbol("square.grid.2x2") } state: { Text(L("status.gridText")) }
            }
            .padding(.horizontal, 16)
        }
        .scrollIndicators(.hidden).padding(.horizontal, -16)
    }

    private func symbol(_ name: String) -> some View { Image(systemName: name).font(.title2).foregroundStyle(Color.quiet) }

    private func choice(_ name: String, on: Bool, action: @escaping () -> Void, @ViewBuilder picture: () -> some View, @ViewBuilder state: () -> some View) -> some View {
        Button(action: action) {
            VStack(alignment: .leading, spacing: 1) {
                Color.paper.aspectRatio(16 / 10, contentMode: .fit).overlay { picture() }.clipShape(.rect(cornerRadius: 11)).padding(.bottom, 5)
                Text(name).font(.subheadline.weight(.semibold)).padding(.horizontal, 6)
                state().font(.footnote).foregroundStyle(Color.quiet).padding(.horizontal, 6)
            }
            .lineLimit(1).padding(5).padding(.bottom, 4).frame(width: 136)
            .background(on ? Color.rail : Color.card, in: .rect(cornerRadius: 16))
            .overlay { if on { RoundedRectangle(cornerRadius: 16).strokeBorder(Color.ink, lineWidth: 1.5) } }
        }
        .buttonStyle(.plain).accessibilityElement(children: .combine).accessibilityAddTraits(on ? [.isButton, .isSelected] : .isButton)
    }

    private func only(_ c: Camera) -> some View {
        HStack(spacing: 8) {
            Text(c.name).fontWeight(.semibold)
            StateLine(camera: c).foregroundStyle(Color.quiet)
            BatteryLabel(camera: c)
        }
        .font(.subheadline).frame(maxWidth: .infinity, alignment: .leading)
    }

    private func toggle(_ id: String) { hiddenList = hidden.symmetricDifference([id]).sorted().joined(separator: " ") }
}

private struct StateLine: View {
    let camera: Camera
    var body: some View { HStack(spacing: 6) { Circle().fill(camera.status.1).frame(width: 9, height: 9); Text(camera.status.0) } }
}

/// What a camera sees, fetched again now and then while somebody looks. Without a camera only a symbol.
private struct Small: View {
    @Environment(Model.self) private var model
    @Environment(\.scenePhase) private var phase
    let camera: String?
    let lost: Bool
    @State private var image: UIImage?

    var body: some View {
        Color.paper
            .overlay { if camera != nil, let image { Image(uiImage: image).resizable().scaledToFill() } else { Image(systemName: lost ? "video.slash" : "video").font(.title2).foregroundStyle(Color.quiet) } }
            .clipped()
            .task(id: "\(camera ?? "")-\(phase == .active)") {
                guard let camera, phase == .active else { return }
                while !Task.isCancelled {
                    // Without an answer the last picture would soon be wrong.
                    let next = (try? await model.api?.picture(camera: camera)).flatMap { UIImage(data: $0) }
                    if Task.isCancelled { return }
                    image = next
                    try? await Task.sleep(for: .seconds(10))
                }
            }
    }
}

/// The cameras that are not connected, behind one line.
private struct Away: View {
    let cameras: [Camera]
    let all: Bool, only: Bool
    @State private var open = false

    var body: some View {
        if !cameras.isEmpty, !only {
            VStack(alignment: .leading, spacing: 6) {
                Button { withAnimation(.snappy) { open.toggle() } } label: {
                    HStack(spacing: 6) { Text(L(all ? "status.allAway" : "status.away", "\(cameras.count)")); Image(systemName: "chevron.down").font(.footnote.weight(.semibold)).rotationEffect(.degrees(open ? 180 : 0)) }
                        .font(.subheadline.weight(.medium)).foregroundStyle(Color.quiet).frame(minHeight: 44).contentShape(.rect)
                }
                .buttonStyle(.plain)
                if open {
                    VStack(alignment: .leading, spacing: 0) {
                        ForEach(cameras) { c in HStack(spacing: 10) { Circle().strokeBorder(Color.gap, lineWidth: 2.5).frame(width: 12, height: 12); Text(c.name) }.frame(minHeight: 38) }
                    }
                    .padding(.horizontal, 16).padding(.vertical, 8).frame(maxWidth: .infinity, alignment: .leading).background(Color.card, in: .rect(cornerRadius: 16))
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading).padding(.vertical, -6)
        }
    }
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
