import SwiftUI

/// Everything that is set up once and then left alone.
struct SettingsView: View {
    @Environment(Model.self) private var model
    @AppStorage("live.direct") private var direct = false
    @State private var leaving = false
    @State private var problem: String?
    /// Kept, so that the page looks right at once and without a connection.
    @AppStorage("admin") private var admin = true
    @State private var access: Access?
    @State private var naming = false
    @State private var dog = ""

    var body: some View {
        List {
            PageTitle(L("settings.title")).row
            if let problem { Text(problem).listRowBackground(Color.badBack) }
            if Release.update(model.state) != nil { Section { UpdateHint().padding(.vertical, 6) }.listRowBackground(Color.card) }
            Section {
                NavigationLink { CamerasView() } label: { row("video", "settings.cameras", "settings.camerasText") }
                NavigationLink { CameraModeView() } label: { row("iphone", "film.title", "settings.filmText") }
                if admin {
                    if let now = access?.dog {
                        Button { dog = now; naming = true } label: { row("pawprint", "settings.dog", text: now) }.buttonStyle(.plain)
                    }
                    NavigationLink { ReactionsView() } label: { row("bell", "nav.reactions", "settings.reactionsText") }
                    NavigationLink { CalmView() } label: { row("moon", "states.title", "settings.calmText") }
                    if let access, access.hasPeople {
                        NavigationLink { PeopleView(access: access) } label: { row("person.2", "people.title", "settings.peopleText") }
                    }
                }
                NavigationLink { NewsView() } label: { row("sparkles", "news.title", "settings.newsText") }
            }
            .listRowBackground(Color.card)
            Section {
                HStack(spacing: 0) {
                    Toggle(L("settings.direct"), isOn: $direct)
                    Help(text: L("settings.directHelp"))
                }
            }
            .listRowBackground(Color.card)
            Section { Button(L("signin.out"), role: .destructive) { leaving = true }.foregroundStyle(.red) }.listRowBackground(Color.card)
            Versions().listRowBackground(Color.clear)
        }
        .scrollContentBackground(.hidden).background(Color.paper)
        .page(L("settings.title"))
        .task { await load() }
        .alert(L("settings.dog"), isPresented: $naming) {
            TextField(L("settings.dog"), text: $dog)
            Button(L("save"), action: rename)
            Button(L("cancel"), role: .cancel) {}
        } message: { Text(L("settings.dogText")) }
        .alert(L("signin.outTitle"), isPresented: $leaving) {
            Button(L("signin.out"), role: .destructive) { Task { do { try await model.signOut() } catch { problem = error.localizedDescription } } }
            Button(L("cancel"), role: .cancel) {}
        } message: { Text(L("signin.outText")) }
    }

    private func load() async {
        if let now = try? await model.api?.access() { admin = now.admin; access = now }
    }

    private func rename() {
        Task {
            do { try await model.api?.setDog(dog.trimmingCharacters(in: .whitespacesAndNewlines)); problem = nil } catch { problem = error.localizedDescription }
            await load()
        }
    }

    private func row(_ icon: String, _ title: String, _ text: String) -> some View { row(icon, title, text: L(text)) }
    private func row(_ icon: String, _ title: String, text: String) -> some View {
        Label {
            VStack(alignment: .leading, spacing: 2) { Text(L(title)).font(.body.weight(.semibold)); Text(text).font(.footnote).foregroundStyle(Color.quiet) }
        } icon: { Image(systemName: icon).foregroundStyle(Color.quiet) }
        .padding(.vertical, 4).frame(maxWidth: .infinity, alignment: .leading).contentShape(.rect)
    }
}

/// Every camera with what it hears and sees, to check how it stands.
private struct CamerasView: View {
    @Environment(Model.self) private var model
    var body: some View {
        ScrollView {
            VStack(spacing: 16) {
                PageTitle(L("settings.cameras"))
                if let f = model.failure { Notice(text: f.localizedDescription) }
                if let s = model.state {
                    if s.cameras.isEmpty { ContentUnavailableView(L("home.noCameras"), systemImage: "video.slash", description: Text(L("home.noCamerasText"))) }
                    ForEach(s.cameras) { CameraCard(camera: $0) }
                }
            }
            .padding(.horizontal, 16).padding(.bottom, 16).frame(maxWidth: 700).frame(maxWidth: .infinity)
        }
        .background(Color.paper).page(L("settings.cameras"))
    }
}
