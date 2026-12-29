import SwiftUI

/// What happened, newest first, from coming home back to leaving. Sounds of the dog show a picture.
struct Story: View {
    let session: SessionDetail
    let open: (DoggofonEvent) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            if let end = session.end { moment(end, .calm) { title(L("story.back"), L("story.lasted", duration(session.summary.seconds))) } }
            let events = session.events.sorted { $0.start > $1.start }
            let after = session.summary.settled ?? 0, rest = session.start.addingTimeInterval(Double(after))
            // Where the moment belongs: after everything that began before it.
            let before = after > 0 ? events.first { $0.start < rest }?.id : nil
            ForEach(events) { e in
                if e.id == before { moment(rest, .calm) { title(L("story.settled"), L("story.after", duration(after))) } }
                moment(e.start, .tone(e.tone)) {
                    Button { open(e) } label: {
                        VStack(alignment: .leading, spacing: 10) {
                            HStack {
                                VStack(alignment: .leading, spacing: 4) { title(e.title, detail(e)); Tags(labels: e.labels) }
                                Spacer()
                                if e.clip, e.tone != "sound" { Image(systemName: "play.fill").font(.subheadline).foregroundStyle(Color.quiet) }
                            }
                            if e.clip, e.tone == "sound" { Still(session: session.id, event: e.id) }
                        }
                        .contentShape(.rect)
                    }
                    // Not disabled: that would fade exactly the times nobody could watch.
                    .buttonStyle(.plain).allowsHitTesting(!e.gap).accessibilityRemoveTraits(e.gap ? .isButton : [])
                }
            }
            moment(session.start, .calm, last: true) { title(L("home.alone"), session.cameras.values.sorted().joined(separator: ", ")) }
        }
    }

    private func moment(_ at: Date, _ tone: Color, last: Bool = false, @ViewBuilder content: () -> some View) -> some View {
        HStack(alignment: .top, spacing: 12) {
            Text(clock(at)).font(.subheadline.weight(.semibold)).monospacedDigit().foregroundStyle(Color.quiet).frame(minWidth: 46, alignment: .leading).padding(.top, 1)
            VStack(spacing: 4) {
                Circle().fill(tone).frame(width: 13, height: 13).padding(.top, 4)
                if !last { Capsule().fill(Color.band).frame(width: 3).frame(maxHeight: .infinity) }
            }
            content().frame(maxWidth: .infinity, alignment: .leading).padding(.bottom, last ? 0 : 20)
        }
        .fixedSize(horizontal: false, vertical: true)
    }

    private func title(_ name: String, _ text: String) -> some View {
        VStack(alignment: .leading, spacing: 2) { Text(name).font(.headline); Text(text).font(.subheadline).foregroundStyle(Color.quiet) }.accessibilityElement(children: .combine)
    }

    private func place(_ e: DoggofonEvent) -> String? {
        let n = e.views?.count ?? 1
        return n > 1 ? L("session.cameras", "\(n)") : session.cameras[e.camera]
    }

    private func detail(_ e: DoggofonEvent) -> String {
        [duration(max(1, Int(e.end.timeIntervalSince(e.start)))), session.cameras.count > 1 ? place(e) : nil, e.clip || e.gap ? nil : L("session.withoutClip")].compactMap { $0 }.joined(separator: ", ")
    }
}

/// A picture from the clip of an event; without one there is simply no picture.
private struct Still: View {
    @Environment(Model.self) private var model
    let session, event: Int64
    @State private var image: UIImage?
    @State private var broken = false

    var body: some View {
        if !broken {
            Color.rail.aspectRatio(16 / 9, contentMode: .fit)
                .overlay { if let image { Image(uiImage: image).resizable().scaledToFill() } }
                .clipShape(.rect(cornerRadius: 18))
                .overlay(alignment: .bottomLeading) {
                    Image(systemName: "play.fill").foregroundStyle(Color(red: 0.063, green: 0.125, blue: 0.2)).frame(width: 44, height: 44).background(.white, in: .circle).padding(12)
                }
                .accessibilityHidden(true)
                .task {
                    guard image == nil, let api = model.api else { return }
                    do { image = UIImage(data: try await api.still(session: session, event: event)); broken = image == nil } catch { if !Task.isCancelled { broken = true } }
                }
        }
    }
}
