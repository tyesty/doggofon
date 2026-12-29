import SwiftUI

/// The release of this app, and whether there is a newer one.
enum Release {
    static let app = Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? ""
    /// Where the system installs a newer one; an app cannot do that itself.
    static let store = (Bundle.main.object(forInfoDictionaryKey: "DoggofonUpdates") as? String).flatMap(URL.init)

    /// The newer release the server knows about.
    static func update(_ state: LiveState?) -> String? {
        guard let new = state?.appVersion, !new.isEmpty, app.compare(new, options: .numeric) == .orderedAscending else { return nil }
        return new
    }
}

/// The way to a newer app; empty when there is none.
struct UpdateHint: View {
    @Environment(Model.self) private var model
    @Environment(\.openURL) private var open
    @State private var problem = false

    var body: some View {
        if let new = Release.update(model.state), let store = Release.store {
            VStack(alignment: .leading, spacing: 12) {
                Text(L("version.new")).fontWeight(.semibold)
                Text(L("version.newText", new)).font(.subheadline).foregroundStyle(Color.quiet).fixedSize(horizontal: false, vertical: true)
                Button(L("version.update")) { open(store) { problem = !$0 } }.buttonStyle(MainButton())
                if problem { Notice(text: L("version.noStore")) }
            }
        }
    }
}

/// What people notice in each version, the newest first.
struct NewsList: View {
    @Environment(Model.self) private var model
    @State private var list: [News]?
    @State private var problem: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 16) {
            if let problem { Notice(text: problem) }
            if let list {
                ForEach(list) { n in
                    VStack(alignment: .leading, spacing: 10) {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(L("news.version", n.version)).font(.heading(.headline)).accessibilityAddTraits(.isHeader)
                            if let day = n.day { Text(day.formatted(.dateTime.day().month(.wide).year())).font(.subheadline).foregroundStyle(Color.quiet) }
                        }
                        ForEach(n.items, id: \.self) { item in
                            HStack(alignment: .firstTextBaseline, spacing: 10) {
                                Circle().fill(Color.quiet).frame(width: 5, height: 5).offset(y: -3).accessibilityHidden(true)
                                Text(item).fixedSize(horizontal: false, vertical: true)
                            }
                        }
                    }
                    .cardStyle()
                }
            } else if problem == nil { ProgressView().frame(maxWidth: .infinity).padding(40) }
        }
        .task {
            do { list = try await model.api?.news(); problem = nil } catch is CancellationError {} catch let e as DoggofonError {
                // Servers before 0.23 have no news.
                problem = e.code == "not_found" ? L("news.old") : e.localizedDescription
            } catch { problem = error.localizedDescription }
        }
    }
}

#if os(iOS)
struct NewsView: View {
    var body: some View {
        ScrollView {
            VStack(spacing: 16) { PageTitle(L("news.title")); NewsList() }
                .padding(.horizontal, 16).padding(.bottom, 16).frame(maxWidth: 700).frame(maxWidth: .infinity)
        }
        .background(Color.paper).page(L("news.title"))
    }
}
#else
private struct NewsSheet: View {
    @Environment(\.dismiss) private var dismiss
    var body: some View {
        NavigationStack {
            ScrollView { NewsList().padding(16) }
                .background(Color.paper).navigationTitle(L("news.title"))
                .toolbar { ToolbarItem(placement: .cancellationAction) { Button(L("close")) { dismiss() } } }
        }
        .tint(Color.ink).frame(minWidth: 460, minHeight: 480)
    }
}
#endif

/// Which release of the app runs, and which one of Doggofon it talks to.
struct Versions: View {
    @Environment(Model.self) private var model
    @State private var reading = false
    #if os(macOS)
    @State private var news = false
    #endif

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(L("version.app", Release.app))
            if let server = model.state?.version { Text(L("version.server", server)) }
            HStack(spacing: 14) {
                #if os(macOS)
                Button { news = true } label: { Text(L("news.title")).underline() }.sheet(isPresented: $news) { NewsSheet() }
                #endif
                Button { reading = true } label: { Text(L("version.licenses")).underline() }
            }
            .buttonStyle(.plain).padding(.top, 4)
        }
        .font(.footnote).foregroundStyle(Color.quiet)
        .sheet(isPresented: $reading) { Licenses() }
    }
}

/// The licenses of the libraries inside the app.
private struct Licenses: View {
    @Environment(\.dismiss) private var dismiss
    /// In paragraphs, because one text of this length would not scroll smoothly.
    private static let parts = (Bundle.main.url(forResource: "Licenses", withExtension: "txt").flatMap { try? String(contentsOf: $0, encoding: .utf8) } ?? "").components(separatedBy: "\n\n")
    var body: some View {
        NavigationStack {
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 10) {
                    ForEach(Self.parts.indices, id: \.self) { Text(verbatim: Self.parts[$0]).font(.caption.monospaced()) }
                }
                .padding(16).frame(maxWidth: .infinity, alignment: .leading)
            }
            .background(Color.paper).navigationTitle(L("version.licenses"))
            .toolbar { ToolbarItem(placement: .cancellationAction) { Button(L("close")) { dismiss() } } }
        }
        .tint(Color.ink)
        #if os(macOS)
        .frame(minWidth: 560, minHeight: 480)
        #endif
    }
}
