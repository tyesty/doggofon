import SwiftUI

/// What counts as calm: a profile, and states that people make themselves.
struct CalmView: View {
    @Environment(Model.self) private var model
    @State private var rules: CalmRules?
    @State private var problem: String?
    @State private var editing: OwnState?
    private static let own = "own"

    var body: some View {
        List {
            PageTitle(L("states.title"), help: L("states.help")).row
            if let problem { Text(problem).listRowBackground(Color.badBack) }
            if let rules {
                Section {
                    ForEach(rules.profiles) { p in profile(p, on: p.id == rules.profile) }
                    if rules.profile == Self.own {
                        NavigationLink(L("states.rate")) { RatingView(rules: rules, save: save) }
                    }
                } header: { Text(L("states.profile")).textCase(nil) }
                .listRowBackground(Color.card)
                Section {
                    ForEach(rules.own) { s in state(s, rules) }
                    if rules.own.count < rules.maxStates {
                        Button { editing = .new } label: { Label(L("states.add"), systemImage: "plus").fontWeight(.semibold) }.foregroundStyle(Color.ink)
                    }
                } header: {
                    HStack(spacing: 0) { Text(L("states.own")); Help(text: L("states.ownHelp")) }.textCase(nil)
                }
                .listRowBackground(Color.card)
            }
        }
        .scrollContentBackground(.hidden).background(Color.paper)
        .page(L("states.title"))
        .overlay { if rules == nil, problem == nil { ProgressView() } }
        .refreshable { await load() }
        .task { await load() }
        .sheet(item: $editing) { s in
            if let rules { StateSheet(state: s, rules: rules, save: store) }
        }
    }

    private func profile(_ p: CalmRules.Profile, on: Bool) -> some View {
        Button { if !on { choose(p.id) } } label: {
            HStack(spacing: 14) {
                Image(systemName: on ? "largecircle.fill.circle" : "circle").font(.title3).foregroundStyle(on ? Color.main : Color.quiet)
                VStack(alignment: .leading, spacing: 2) { Text(p.name).fontWeight(.semibold); Text(p.text).font(.subheadline).foregroundStyle(Color.quiet) }
            }
            .padding(.vertical, 4).frame(maxWidth: .infinity, alignment: .leading).contentShape(.rect)
        }
        .buttonStyle(.plain).accessibilityAddTraits(on ? .isSelected : [])
    }

    private func state(_ s: OwnState, _ rules: CalmRules) -> some View {
        Button { editing = s } label: {
            HStack(spacing: 12) {
                StateLabel(state: s, rules: rules)
                Spacer(minLength: 0)
                if s.notify { Image(systemName: "bell").foregroundStyle(Color.quiet).accessibilityLabel(L("states.withMessage")) }
                Image(systemName: "chevron.right").font(.footnote.weight(.semibold)).foregroundStyle(Color.quiet).accessibilityHidden(true)
            }
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
    }

    private func load() async {
        do {
            if let new = try await model.api?.calmRules() { rules = new }
            problem = nil
        } catch is CancellationError {} catch { problem = error.localizedDescription }
    }

    private func choose(_ profile: String) {
        guard var new = rules else { return }
        new.profile = profile
        rules = new // at once, the answer follows
        Task { try? await save(new) }
    }

    private func save(_ new: CalmRules) async throws {
        do {
            if let now = try await model.api?.setCalmRules(new) { rules = now }
            problem = nil
        } catch {
            await load()
            problem = error.localizedDescription
            throw error
        }
    }

    /// Adds, changes or, with remove, deletes a state.
    private func store(_ s: OwnState, remove: Bool) async throws {
        guard var new = rules else { return }
        if let i = new.own.firstIndex(where: { $0.id == s.id }) {
            if remove { new.own.remove(at: i) } else { new.own[i] = s }
        } else { new.own.append(s) }
        try await save(new)
    }
}

extension OwnState {
    static let resting = "resting"
    static var new: OwnState { OwnState(id: 0, name: "", when: [], times: 0, minutes: 0, calm: false, notify: true) }
}

private func minutes(_ n: Int) -> String { L(n == 1 ? "states.minute" : "states.minutes", String(n)) }

/// Name and rule of a state, with the color of its rating.
private struct StateLabel: View {
    let state: OwnState
    let rules: CalmRules

    private var rule: String {
        let when = state.when.map { k in rules.kinds.first { $0.kind == k }?.name ?? k }.joined(separator: L("states.or"))
        if state.times > 0 { return L("states.ruleOften", when, String(state.times), minutes(state.minutes)) }
        return state.minutes > 0 ? L("states.ruleLasts", when, minutes(state.minutes)) : when
    }

    var body: some View {
        HStack(spacing: 12) {
            Circle().fill(state.calm ? Color.calm : Color.sound).frame(width: 12, height: 12).accessibilityLabel(L(state.calm ? "states.calm" : "states.restless"))
            VStack(alignment: .leading, spacing: 2) { Text(state.name).fontWeight(.semibold); Text(rule).font(.subheadline).foregroundStyle(Color.quiet) }
        }
        .padding(.vertical, 4)
    }
}

private struct RatingPicker: View {
    let title: String
    @Binding var calm: Bool
    var body: some View {
        HStack {
            Text(title)
            Spacer()
            Picker(title, selection: $calm) { Text(L("states.calm")).tag(true); Text(L("states.restless")).tag(false) }
                .pickerStyle(.segmented).fixedSize()
        }
    }
}

/// Every behaviour on its own.
private struct RatingView: View {
    @State var rules: CalmRules
    let save: (CalmRules) async throws -> Void
    @State private var problem: String?

    var body: some View {
        List {
            PageTitle(L("states.rate")).row
            if let problem { Text(problem).listRowBackground(Color.badBack) }
            ForEach(rules.rated) { r in
                RatingPicker(title: r.name, calm: Binding(get: { r.own }, set: { set(r.kind, $0) })).listRowBackground(Color.card)
            }
        }
        .scrollContentBackground(.hidden).background(Color.paper)
        .page(L("states.rate"))
    }

    private func set(_ kind: String, _ calm: Bool) {
        guard let i = rules.rated.firstIndex(where: { $0.kind == kind }), rules.rated[i].own != calm else { return }
        rules.rated[i].own = calm
        let new = rules
        Task {
            do { try await save(new); problem = nil } catch {
                problem = error.localizedDescription
                if rules.rated[i].own == calm { rules.rated[i].own = !calm }
            }
        }
    }
}

/// A new state begins with the templates, an existing one opens at once.
private struct StateSheet: View {
    let state: OwnState
    let rules: CalmRules
    let save: (OwnState, Bool) async throws -> Void
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            if state.id != 0 { StateEditor(state: state, rules: rules, save: save, close: { dismiss() }) } else {
                List {
                    Section {
                        ForEach(rules.templates, id: \.name) { t in link(t) { StateLabel(state: t, rules: rules) } }
                    } header: { Text(L("states.templates")).textCase(nil) }
                    Section { link(.new) { Text(L("states.ownRule")).fontWeight(.semibold) } } header: { Text(L("states.noTemplate")).textCase(nil) }
                }
                .scrollContentBackground(.hidden).background(Color.paper)
                .navigationTitle(L("states.add")).navigationBarTitleDisplayMode(.inline)
                .toolbar { ToolbarItem(placement: .cancellationAction) { Button(L("cancel")) { dismiss() } } }
            }
        }
        .tint(Color.ink)
    }

    private func link(_ s: OwnState, @ViewBuilder label: () -> some View) -> some View {
        NavigationLink { StateEditor(state: s, rules: rules, save: save, close: { dismiss() }) } label: { label() }.listRowBackground(Color.card)
    }
}

private struct StateEditor: View {
    @State var state: OwnState
    let rules: CalmRules
    let save: (OwnState, Bool) async throws -> Void
    let close: () -> Void
    @State private var busy = false
    @State private var asking = false
    @State private var problem: String?

    private enum Mode: String, CaseIterable { case now, often, lasts }
    private var mode: Binding<Mode> {
        Binding(get: { state.times > 0 ? .often : state.minutes > 0 ? .lasts : .now }, set: { m in
            state.times = m == .often ? 3 : 0
            state.minutes = m == .now ? 0 : state.minutes > 0 ? state.minutes : 10
        })
    }
    /// Resting cannot happen several times, it only goes on.
    private var modes: [Mode] { state.when.contains(OwnState.resting) ? [.now, .lasts] : Mode.allCases }
    private var name: String { state.name.trimmingCharacters(in: .whitespacesAndNewlines) }

    var body: some View {
        List {
            if let problem { Text(problem).listRowBackground(Color.badBack) }
            Section {
                LabeledContent(L("states.name")) {
                    TextField(L("states.name"), text: $state.name).multilineTextAlignment(.trailing)
                        .onChange(of: state.name) { _, new in if new.count > 40 { state.name = String(new.prefix(40)) } }
                }
            }
            .listRowBackground(Color.card)
            Section {
                NavigationLink { TriggerView(state: $state, kinds: rules.kinds) } label: {
                    LabeledContent(L("states.when"), value: rules.kinds.filter { state.when.contains($0.kind) }.map(\.name).joined(separator: ", "))
                }
                Picker(L("states.condition"), selection: mode) { ForEach(modes, id: \.self) { Text(L("states." + $0.rawValue)).tag($0) } }
                if state.times > 0 {
                    Picker(L("states.number"), selection: $state.times) { ForEach(choices(rules.times, state.times), id: \.self) { Text(L("states.times", String($0))).tag($0) } }
                }
                if state.minutes > 0 {
                    Picker(L(state.times > 0 ? "states.period" : "states.length"), selection: $state.minutes) { ForEach(choices(rules.minutes, state.minutes), id: \.self) { Text(minutes($0)).tag($0) } }
                }
            } header: { Text(L("states.rule")).textCase(nil) }
            .listRowBackground(Color.card)
            Section {
                RatingPicker(title: L("states.rating"), calm: $state.calm)
                HStack(spacing: 0) { Text(L("states.notify")); Help(text: L("states.notifyHelp")); Toggle(L("states.notify"), isOn: $state.notify).labelsHidden().frame(maxWidth: .infinity, alignment: .trailing).tint(.green) }
            } header: { Text(L("states.effect")).textCase(nil) }
            .listRowBackground(Color.card)
            if state.id != 0 {
                Section { Button(L("states.delete"), role: .destructive) { asking = true }.foregroundStyle(.red).frame(maxWidth: .infinity) }.listRowBackground(Color.card)
            }
        }
        .scrollContentBackground(.hidden).background(Color.paper).disabled(busy)
        .navigationTitle(L(state.id == 0 ? "states.add" : "states.edit")).navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if state.id != 0 { ToolbarItem(placement: .cancellationAction) { Button(L("cancel"), action: close) } }
            ToolbarItem(placement: .confirmationAction) { Button(L("states.save")) { run(remove: false) }.disabled(busy || name.isEmpty || state.when.isEmpty) }
        }
        .alert(L("states.deleteTitle", state.name), isPresented: $asking) {
            Button(L("states.delete"), role: .destructive) { run(remove: true) }
            Button(L("cancel"), role: .cancel) {}
        } message: { Text(L("states.deleteText")) }
    }

    /// A number that is not among the choices must not change by itself.
    private func choices(_ list: [Int], _ now: Int) -> [Int] { Set(list + [now]).sorted() }

    private func run(remove: Bool) {
        busy = true
        Task {
            do { try await save(state, remove); close() } catch { problem = error.localizedDescription }
            busy = false
        }
    }
}

/// What a state is about.
private struct TriggerView: View {
    @Binding var state: OwnState
    let kinds: [CalmRules.Kind]

    var body: some View {
        List {
            ForEach(kinds) { k in
                let on = state.when.contains(k.kind)
                Button { toggle(k.kind) } label: {
                    HStack { Text(k.name); Spacer(); if on { Image(systemName: "checkmark").fontWeight(.semibold) } }.contentShape(.rect)
                }
                .buttonStyle(.plain).accessibilityAddTraits(on ? .isSelected : []).listRowBackground(Color.card)
            }
        }
        .scrollContentBackground(.hidden).background(Color.paper)
        .navigationTitle(L("states.when")).navigationBarTitleDisplayMode(.inline)
        .toolbar { ToolbarItem(placement: .primaryAction) { Help(text: L("states.whenHelp")) } }
    }

    private func toggle(_ kind: String) {
        state.when = kinds.map(\.kind).filter { ($0 == kind) != state.when.contains($0) }
        if state.when.contains(OwnState.resting), state.times > 0 { state.times = 0 }
    }
}
