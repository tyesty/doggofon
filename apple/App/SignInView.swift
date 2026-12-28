import AuthenticationServices
import SwiftUI

struct SignInView: View {
    @Environment(Model.self) private var model
    @Environment(\.webAuthenticationSession) private var web
    @AppStorage("server") private var server = ""
    @State private var problem: String?
    @State private var busy = false
    @State private var setting = false

    var body: some View {
        VStack(spacing: 16) {
            Spacer()
            Image("Splash").accessibilityLabel("Doggofon")
            Spacer()
            if let problem { Notice(text: problem) }
            Button(L("signin.button")) { Task { await signIn() } }.buttonStyle(MainButton()).disabled(busy)
        }
        .frame(maxWidth: 480).padding(24).frame(maxWidth: .infinity).background(Color.paper)
        .overlay(alignment: .topTrailing) {
            Button(L("settings.title"), systemImage: "gearshape") { setting = true }
                .labelStyle(.iconOnly).font(.title2).foregroundStyle(Color.quiet).frame(width: 48, height: 48).contentShape(.rect).buttonStyle(.plain)
                .padding(.trailing, 12).disabled(busy)
        }
        .sheet(isPresented: $setting) { ServerSheet(server: $server).onDisappear { problem = nil } }
    }

    private func signIn() async {
        problem = nil
        guard let url = Self.address(server) else { return setting = true }
        busy = true
        defer { busy = false }
        let verifier = PKCE.verifier()
        do {
            let back = try await web.authenticate(using: API.signInURL(server: url, verifier: verifier, device: Device.name), callbackURLScheme: "doggofon")
            let items = URLComponents(url: back, resolvingAgainstBaseURL: false)?.queryItems ?? []
            guard let code = items.first(where: { $0.name == "code" })?.value else {
                let key = "signin." + (items.first { $0.name == "error" }?.value ?? "failed")
                return problem = L(Texts.has(key) ? key : "signin.failed")
            }
            model.signedIn(try await API.token(server: url, code: code, verifier: verifier))
        } catch let e as ASWebAuthenticationSessionError where e.code == .canceledLogin {
        } catch { problem = L("signin.failed") }
    }

    /// What people typed as an address, nil when it is none. Nobody has to type https://.
    static func address(_ typed: String) -> URL? {
        let raw = typed.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let parts = URLComponents(string: raw.contains("://") ? raw : "https://" + raw), let host = parts.host, !host.isEmpty,
              ["", "/"].contains(parts.path), parts.user == nil, parts.query == nil, parts.fragment == nil else { return nil }
        var secure = parts.scheme?.lowercased() == "https"
        #if DEBUG
        if host == "localhost" { secure = true } // for trying things out during development
        #endif
        guard secure else { return nil }
        var server = parts
        server.path = ""
        return server.url
    }
}

/// Where Doggofon runs. It is entered once, so it stays out of the way.
private struct ServerSheet: View {
    @Binding var server: String
    @Environment(\.dismiss) private var dismiss
    @State private var typed = ""
    @State private var wrong = false

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    TextField(L("signin.server"), text: $typed, prompt: Text(verbatim: "https://doggofon.example.com")).autocorrectionDisabled()
                        #if os(iOS)
                        .keyboardType(.URL).textInputAutocapitalization(.never)
                        #endif
                        .submitLabel(.done).onSubmit(save).onChange(of: typed) { wrong = false }
                } header: { Text(L("signin.server")) } footer: {
                    if wrong { Text(L("signin.badServer")).foregroundStyle(.red) }
                }
            }
            .formStyle(.grouped)
            .navigationTitle(L("settings.title"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button(L("cancel")) { dismiss() } }
                ToolbarItem(placement: .confirmationAction) { Button(L("save"), action: save) }
            }
        }
        .presentationDetents([.medium])
        .onAppear { typed = SignInView.address(server) == nil ? "" : server }
    }

    private func save() {
        guard let url = SignInView.address(typed) else { return wrong = true }
        server = url.absoluteString
        dismiss()
    }
}
