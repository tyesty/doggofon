import AVKit
import SwiftUI

/// The clip of an event and the labels people give it.
struct EventSheet: View {
    @Environment(Model.self) private var model
    @Environment(\.dismiss) private var dismiss
    let event: DoggofonEvent
    let session: Int64
    /// Set in the search results, where the recording is not on the screen yet.
    var openSession: (() -> Void)?

    @State private var labels: [String] = []
    @State private var known: [LabelCount] = []
    @State private var text = ""
    @State private var url: URL?
    @State private var problem: String?
    @State private var saving = false
    @State private var view: Int64?

    private var suggested: String { labels.isEmpty ? event.suggested : "" }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    if let problem { Notice(text: problem) }
                    if event.clip {
                        Group { if let url { ClipPlayer(url: url).id(url) } else { ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity) } }
                            .aspectRatio(16 / 9, contentMode: .fit).background(.black).clipShape(.rect(cornerRadius: 12))
                        let views = (event.views ?? []).filter(\.clip)
                        if views.count > 1 { Flow { ForEach(views) { v in Chip(text: v.name, on: v.id == (view ?? event.id)) { view = v.id }.accessibilityAddTraits(v.id == (view ?? event.id) ? .isSelected : []) } } }
                    } else { Text(L("session.noClip")).foregroundStyle(Color.quiet) }
                    if !event.before.isEmpty {
                        VStack(alignment: .leading, spacing: 4) {
                            HStack(spacing: 0) { Text(L("before.title")).font(.headline); Help(text: L("before.help")) }
                            ForEach(event.before, id: \.self) { Text(L("before.item", $0.name, duration(max(1, $0.seconds)))) }
                        }
                    }
                    HStack(spacing: 0) { Text(L("label.title")).font(.headline); Help(text: L("label.help")) }
                    if !labels.isEmpty {
                        Flow { ForEach(labels, id: \.self) { l in
                            Chip(text: l, icon: "xmark", on: true) { save(labels.filter { $0 != l }) }.accessibilityLabel(L("label.remove", l))
                        } }
                    }
                    HStack {
                        TextField(L("label.placeholder"), text: $text).submitLabel(.done).onSubmit(add)
                            .padding(.horizontal, 14).frame(minHeight: 46).background(Color.card, in: .rect(cornerRadius: 12))
                        Button(L("label.add"), action: add).buttonStyle(.bordered).controlSize(.large).disabled(text.trimmingCharacters(in: .whitespaces).isEmpty)
                    }
                    let more = known.filter { !labels.contains($0.name) && $0.name != suggested }.prefix(8)
                    if !suggested.isEmpty || !more.isEmpty { Flow {
                        if !suggested.isEmpty { Chip(text: L("label.suggested", suggested), icon: "plus", on: true) { save([suggested]) } }
                        ForEach(more, id: \.name) { l in Chip(text: l.name, icon: "plus") { save(labels + [l.name]) } }
                    } }
                }
                .disabled(saving).padding(16).frame(maxWidth: 700).frame(maxWidth: .infinity)
            }
            .background(Color.paper)
            .navigationTitle("\(event.title), \(clock(event.start, seconds: true))").navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) { Button(L("done")) { dismiss() } }
                if let openSession { ToolbarItem(placement: .bottomBar) { Button(L("label.session")) { dismiss(); openSession() } } }
            }
        }
        .task {
            labels = event.labels
            guard let api = model.api else { return }
            do {
                known = try await api.labels()
            } catch is CancellationError {} catch { problem = error.localizedDescription }
        }
        .task(id: view) {
            guard event.clip, let api = model.api else { return }
            do { url = try await api.clip(session: session, event: view ?? event.id) } catch is CancellationError {} catch { problem = error.localizedDescription }
        }
    }

    private func add() {
        let new = text.trimmingCharacters(in: .whitespaces)
        if !new.isEmpty { save(labels + [new]) }
    }

    private func save(_ next: [String]) {
        guard let api = model.api, !saving else { return }
        saving = true
        Task {
            defer { saving = false }
            do {
                labels = try await api.setLabels(event.id, next)
                text = ""
                problem = nil
            } catch { problem = error.localizedDescription }
        }
    }
}

private struct ClipPlayer: View {
    let url: URL
    @State private var player: AVPlayer?
    var body: some View {
        VideoPlayer(player: player)
            .onAppear {
                if !Filming.shared.on { Peer.audio(recording: false) }
                player = AVPlayer(url: url)
                player?.play()
            }
            .onDisappear { player?.pause() }
    }
}

struct Chip: View {
    let text: String
    var icon: String?
    var on = false
    let action: () -> Void
    var body: some View {
        Button(action: action) {
            HStack(spacing: 6) {
                Text(text).lineLimit(1)
                if let icon { Image(systemName: icon).font(.caption.weight(.semibold)) }
            }
            .font(.subheadline.weight(on ? .semibold : .regular)).padding(.horizontal, 14).frame(minHeight: 40)
            .foregroundStyle(on ? Color.onMain : Color.ink).background(on ? Color.main : Color.card, in: .capsule)
        }
        .buttonStyle(.plain)
    }
}

/// Labels in a list, only to read.
struct Tags: View {
    let labels: [String]
    var body: some View {
        if !labels.isEmpty {
            Flow(spacing: 6) { ForEach(labels, id: \.self) { Text($0).font(.footnote.weight(.medium)).lineLimit(1).padding(.horizontal, 9).padding(.vertical, 2).background(Color.rail, in: .capsule) } }
        }
    }
}

/// Places its views side by side and wraps like text.
struct Flow: Layout {
    var spacing: CGFloat = 8

    private func rows(_ width: CGFloat, _ views: Subviews) -> (places: [CGPoint], size: CGSize) {
        var places: [CGPoint] = [], x: CGFloat = 0, y: CGFloat = 0, row: CGFloat = 0, widest: CGFloat = 0
        for v in views {
            let s = v.sizeThatFits(.init(width: width, height: nil))
            if x > 0, x + s.width > width { (x, y, row) = (0, y + row + spacing, 0) }
            places.append(CGPoint(x: x, y: y))
            x += s.width + spacing
            row = max(row, s.height)
            widest = max(widest, x - spacing)
        }
        return (places, CGSize(width: widest, height: y + row))
    }

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize { rows(proposal.width ?? .infinity, subviews).size }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        for (v, p) in zip(subviews, rows(bounds.width, subviews).places) {
            v.place(at: CGPoint(x: bounds.minX + p.x, y: bounds.minY + p.y), proposal: .init(width: bounds.width, height: nil))
        }
    }
}
