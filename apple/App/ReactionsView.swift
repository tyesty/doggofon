import SwiftUI

/// What Doggofon does when it notices something. The kinds and choices come from the server.
struct ReactionsView: View {
    @Environment(Model.self) private var model
    @State private var list: [Reaction] = []
    @State private var span: ClipSpan?
    @State private var problem: String?

    private var groups: [String] { list.reduce(into: []) { if !$0.contains($1.group) { $0.append($1.group) } } }

    var body: some View {
        List {
            PageTitle(L("reactions.title"), help: L("reactions.help")).row
            if let problem { Text(problem).listRowBackground(Color.badBack) }
            ForEach(groups, id: \.self) { group in
                if group == "other" { clips } // above the long list, where it is found
                Section {
                    ForEach(list.filter { $0.group == group }) { r in
                        Picker(r.name, selection: Binding(get: { r.value }, set: { set(r, $0) })) {
                            ForEach(r.choices, id: \.self) { Text(L("reactions." + $0)).tag($0) }
                        }
                        .listRowBackground(Color.card)
                    }
                } header: {
                    HStack(spacing: 0) { Text(L("reactions.group." + group)); Help(text: L("reactions.groupHelp." + group)) }.textCase(nil)
                }
            }
            if !list.isEmpty { SoothingSection() }
        }
        .scrollContentBackground(.hidden).background(Color.paper)
        .page(L("reactions.title"))
        .overlay { if list.isEmpty, problem == nil { ProgressView() } }
        .refreshable { await load() }
        .task { await load() }
    }

    @ViewBuilder private var clips: some View {
        if let span {
            Section {
                seconds("reactions.clip.before", \.before, span)
                seconds("reactions.clip.after", \.after, span)
            } header: {
                HStack(spacing: 0) { Text(L("reactions.clip.title")); Help(text: L("reactions.clip.help")) }.textCase(nil)
            }
        }
    }

    private func seconds(_ title: String, _ side: WritableKeyPath<ClipSpan, Int>, _ now: ClipSpan) -> some View {
        Picker(L(title), selection: Binding(get: { now[keyPath: side] }, set: { v in
            var new = now
            new[keyPath: side] = v
            set(new)
        })) {
            ForEach(0...now.max, id: \.self) { Text(L($0 == 1 ? "reactions.clip.second" : "reactions.clip.seconds", String($0))).tag($0) }
        }
        .listRowBackground(Color.card)
    }

    private func load() async {
        span = try? await model.api?.clipSpan() // an older server does not have it
        do {
            if let new = try await model.api?.reactions() { list = new }
            problem = nil
        } catch is CancellationError {} catch { problem = error.localizedDescription }
    }

    private func set(_ new: ClipSpan) {
        guard let api = model.api else { return }
        span = new
        Task {
            do { try await api.setClipSpan(new) } catch {
                await load()
                problem = error.localizedDescription
            }
        }
    }

    private func set(_ r: Reaction, _ value: String) {
        guard let api = model.api, let i = list.firstIndex(where: { $0.id == r.id }) else { return }
        list[i].value = value
        Task {
            do { try await api.setReaction(r.kind, value) } catch {
                await load()
                problem = error.localizedDescription
            }
        }
    }
}
