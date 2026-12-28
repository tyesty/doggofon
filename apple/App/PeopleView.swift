import SwiftUI

/// Who may sign in. Admins invite others with a link that works once.
struct PeopleView: View {
    let access: Access
    @Environment(Model.self) private var model
    @State private var people: [Person]?
    @State private var problem: String?
    @State private var inviting = false
    @State private var open: Person?

    var body: some View {
        List {
            PageTitle(L("people.title"), help: L("people.help")).row
            if let problem { Text(problem).listRowBackground(Color.badBack) }
            if let people {
                Section {
                    ForEach(people) { p in row(p) }
                    Button { inviting = true } label: { Label(L("people.invite"), systemImage: "plus").fontWeight(.semibold) }.foregroundStyle(Color.ink)
                }
                .listRowBackground(Color.card)
            }
            if let provider = access.provider, !provider.isEmpty {
                Text(L(access.people == true ? "people.providerToo" : "people.provider", provider)).listRowBackground(Color.card)
            }
        }
        .scrollContentBackground(.hidden).background(Color.paper)
        .page(L("people.title"))
        .overlay { if access.people == true, people == nil, problem == nil { ProgressView() } }
        .refreshable { await load() }
        .task { await load() }
        .sheet(isPresented: $inviting, onDismiss: reload) { InviteSheet() }
        .sheet(item: $open, onDismiss: reload) { PersonSheet(person: $0) }
    }

    private func row(_ p: Person) -> some View {
        Button { open = p } label: {
            HStack(spacing: 12) {
                Image(systemName: p.invited == nil ? "person.crop.circle" : "clock").font(.title3).foregroundStyle(Color.quiet).accessibilityHidden(true)
                VStack(alignment: .leading, spacing: 2) { Text(p.name).fontWeight(.semibold); Text(p.about).font(.subheadline).foregroundStyle(Color.quiet) }
                Spacer(minLength: 0)
                Image(systemName: "chevron.right").font(.footnote.weight(.semibold)).foregroundStyle(Color.quiet).accessibilityHidden(true)
            }
            .padding(.vertical, 4).contentShape(.rect)
        }
        .buttonStyle(.plain)
    }

    private func reload() { Task { await load() } }

    private func load() async {
        guard access.people == true else { return }
        do {
            if let new = try await model.api?.people() { people = new }
            problem = nil
        } catch is CancellationError {} catch { problem = error.localizedDescription }
    }
}

private extension Person {
    var about: String { L(admin ? "people.admin" : "people.viewer") + ", " + access }
    /// How they sign in, or how long they still can accept the invitation.
    var access: String {
        if let invited {
            let days = max(1, Int((invited.timeIntervalSinceNow / 86400).rounded(.up)))
            return L(days == 1 ? "people.invited_one" : "people.invited_other", String(days))
        }
        let ways = [passkeys > 0 ? L("people.passkey") : nil, password ? L("people.password") : nil].compactMap(\.self)
        return ways.isEmpty ? L("people.lapsed") : ways.joined(separator: ", ")
    }
}

private struct InviteSheet: View {
    @Environment(Model.self) private var model
    @Environment(\.dismiss) private var dismiss
    @State private var name = ""
    @State private var admin = false
    @State private var link: URL?
    @State private var busy = false
    @State private var problem: String?
    private var trimmed: String { name.trimmingCharacters(in: .whitespacesAndNewlines) }

    var body: some View {
        NavigationStack {
            List {
                if let problem { Text(problem).listRowBackground(Color.badBack) }
                if let link { LinkSection(link: link) } else {
                    Section {
                        LabeledContent(L("states.name")) {
                            TextField(L("states.name"), text: $name).multilineTextAlignment(.trailing).textContentType(.name)
                                .onChange(of: name) { _, new in if new.count > 40 { name = String(new.prefix(40)) } }
                        }
                        Rights(on: $admin)
                    }
                    .listRowBackground(Color.card)
                    Section { Button(L("people.create"), action: create).fontWeight(.semibold).disabled(busy || trimmed.isEmpty) }.listRowBackground(Color.card)
                }
            }
            .scrollContentBackground(.hidden).background(Color.paper)
            .navigationTitle(L("people.inviteTitle")).navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .cancellationAction) { Button(L(link == nil ? "cancel" : "close")) { dismiss() } } }
        }
        .tint(Color.ink)
    }

    private func create() {
        busy = true
        Task {
            do { link = try await model.api?.invite(trimmed, admin: admin); problem = nil } catch { problem = error.localizedDescription }
            busy = false
        }
    }
}

private struct PersonSheet: View {
    let person: Person
    @Environment(Model.self) private var model
    @Environment(\.dismiss) private var dismiss
    @State private var admin: Bool
    @State private var link: URL?
    @State private var busy = false
    @State private var asking = false
    @State private var problem: String?
    init(person: Person) { self.person = person; _admin = State(initialValue: person.admin) }

    var body: some View {
        NavigationStack {
            List {
                if let problem { Text(problem).listRowBackground(Color.badBack) }
                if let link { LinkSection(link: link) } else {
                    Section {
                        Text(person.access.prefix(1).uppercased() + person.access.dropFirst()).foregroundStyle(Color.quiet)
                        if !person.isSelf { Rights(on: Binding(get: { admin }, set: change)) }
                        HStack(spacing: 0) {
                            Button(L("people.newLink")) { run { link = try await model.api?.newLink(for: person.id) } }.buttonStyle(.borderless).frame(maxWidth: .infinity, alignment: .leading)
                            Help(text: L("people.newLinkHelp"))
                        }
                    }
                    .listRowBackground(Color.card)
                    if !person.isSelf {
                        Section { Button(L("people.remove"), role: .destructive) { asking = true }.foregroundStyle(.red) }.listRowBackground(Color.card)
                    }
                }
            }
            .disabled(busy)
            .scrollContentBackground(.hidden).background(Color.paper)
            .navigationTitle(person.name).navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .cancellationAction) { Button(L("close")) { dismiss() } } }
            .alert(L("people.removeTitle", person.name), isPresented: $asking) {
                Button(L("people.remove"), role: .destructive) { run { try await model.api?.remove(person: person.id); dismiss() } }
                Button(L("cancel"), role: .cancel) {}
            } message: { Text(L("people.removeText")) }
        }
        .tint(Color.ink)
    }

    private func change(_ on: Bool) {
        let before = admin
        admin = on // at once, the answer follows
        run { do { try await model.api?.setAdmin(on, for: person.id) } catch { admin = before; throw error } }
    }

    private func run(_ work: @escaping () async throws -> Void) {
        busy = true
        Task {
            do { try await work(); problem = nil } catch { problem = error.localizedDescription }
            busy = false
        }
    }
}

private struct Rights: View {
    @Binding var on: Bool
    var body: some View {
        HStack(spacing: 0) { Toggle(L("people.rights"), isOn: $on).tint(Color.main); Help(text: L("people.rightsHelp")) }
    }
}

/// The link is shown once; the server only keeps its hash.
private struct LinkSection: View {
    let link: URL
    var body: some View {
        Section {
            Text(L("people.once"))
            Text(link.absoluteString).font(.footnote.monospaced()).foregroundStyle(Color.quiet).textSelection(.enabled)
            ShareLink(item: link) { Label(L("people.send"), systemImage: "square.and.arrow.up").fontWeight(.semibold) }
        }
        .listRowBackground(Color.card)
    }
}
