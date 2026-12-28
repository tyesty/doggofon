import SwiftUI

struct HistoryView: View {
    @Environment(Model.self) private var model
    @State private var list: [SessionRow]?
    @State private var labels: [LabelCount] = []
    @State private var text = ""
    @State private var label: String?
    @State private var found: Found?
    @State private var event: FoundEvent?
    @State private var problem: String?
    @State private var round = 0
    @State private var archive = false

    private var query: String { text.trimmingCharacters(in: .whitespaces) }
    private var searching: Bool { !query.isEmpty || label != nil }

    var body: some View {
        @Bindable var model = model
        NavigationStack(path: $model.history) {
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 12) {
                    PageTitle(L(archive ? "archive.title" : "nav.history"))
                    if let problem { Notice(text: problem) }
                    if !labels.isEmpty { filter }
                    if searching { if let found { results(found) } else if problem == nil { ProgressView().padding(60).frame(maxWidth: .infinity) } }
                    else if let list {
                        if list.isEmpty { ContentUnavailableView(L(archive ? "archive.empty" : "history.empty"), systemImage: archive ? "archivebox" : "clock", description: Text(L(archive ? "archive.emptyText" : "history.emptyText"))) }
                        rows(list)
                    } else if problem == nil { ProgressView().padding(60).frame(maxWidth: .infinity) }
                }
                .padding(.horizontal, 16).padding(.bottom, 24).frame(maxWidth: 700).frame(maxWidth: .infinity)
            }
            .background(Color.paper).page(L(archive ? "archive.title" : "nav.history")).refreshable { await load() }
            .toolbar {
                Button(L(archive ? "archive.back" : "archive.title"), systemImage: archive ? "clock.arrow.circlepath" : "archivebox") { list = nil; archive.toggle() }
            }
            .searchable(text: $text, placement: .navigationBarDrawer(displayMode: .always), prompt: L("search.placeholder"))
            .task(id: "\(model.history.count) \(archive)") { await load() }
            .task(id: "\(round)\n\(query)\n\(label ?? "")") { await search() }
            .navigationDestination(for: Int64.self) { SessionView(id: $0) }
            .sheet(item: $event, onDismiss: { Task { await load() } }) { e in
                EventSheet(event: e.event, session: e.session, openSession: { model.history = [e.session] })
            }
        }
    }

    private var filter: some View {
        ScrollView(.horizontal) {
            HStack { ForEach(labels, id: \.name) { l in
                Chip(text: label == l.name ? l.name : "\(l.name) \(l.count)", icon: label == l.name ? "xmark" : nil, on: label == l.name) { label = label == l.name ? nil : l.name }
                    .accessibilityAddTraits(label == l.name ? .isSelected : [])
            } }
        }
        .scrollIndicators(.hidden).scrollClipDisabled()
    }

    @ViewBuilder private func results(_ f: Found) -> some View {
        if f.sessions.isEmpty, f.events.isEmpty { ContentUnavailableView(L("search.none"), systemImage: "magnifyingglass") }
        if !f.sessions.isEmpty { Text(L("search.sessions")).font(.heading(.title3)) }
        rows(f.sessions)
        if !f.events.isEmpty {
            Text("\(L("session.events")) (\(f.events.count)\(f.more ? "+" : ""))").font(.heading(.title3))
            LazyVStack(spacing: 0) {
                ForEach(f.events) { e in
                    Button { event = e } label: {
                        EventRow(event: e.event, detail: [day(e.event.start), clock(e.event.start, seconds: true), e.sessionName].filter { !$0.isEmpty }.joined(separator: " · "))
                    }
                    .buttonStyle(.plain)
                    if e.id != f.events.last?.id { Divider() }
                }
            }
            .padding(.horizontal, 16).background(Color.card, in: .rect(cornerRadius: 18))
        }
        if f.more { Text(L("search.more")).font(.footnote).foregroundStyle(Color.quiet) }
    }

    /// Only what tells the sessions apart; everything else is on their own page.
    @ViewBuilder private func rows(_ list: [SessionRow]) -> some View {
        if !list.isEmpty {
            LazyVStack(spacing: 0) {
                ForEach(list) { s in
                    row(s)
                    if s.id != list.last?.id { Divider() }
                }
            }
            .padding(.horizontal, 16).background(Color.card, in: .rect(cornerRadius: 18))
        }
    }

    private func row(_ s: SessionRow) -> some View {
        NavigationLink(value: s.id) {
            HStack {
                VStack(alignment: .leading, spacing: 2) {
                    Text(s.name.isEmpty ? day(s.start) : s.name).font(.headline)
                    Text((s.name.isEmpty ? "" : day(s.start) + ", ") + "\(clock(s.start)) – \(s.end.map { clock($0) } ?? L("session.running"))").font(.subheadline).foregroundStyle(Color.quiet)
                    if s.archived && searching { Tags(labels: [L("archive.title")]) }
                }
                Spacer()
                Image(systemName: "chevron.right").foregroundStyle(Color.quiet)
            }
            .padding(.vertical, 12).contentShape(.rect)
        }
        .buttonStyle(.plain)
        .contextMenu {
            if s.end != nil {
                Button(L(s.archived ? "archive.restore" : "archive.do"), systemImage: s.archived ? "tray.and.arrow.up" : "archivebox") {
                    Task { do { try await model.api?.archive(s.id, !s.archived); await load() } catch { problem = error.localizedDescription } }
                }
            }
        }
    }

    private func load() async {
        guard let api = model.api else { return }
        do {
            (list, labels) = try await (api.sessions(archived: archive), api.labels())
            if let l = label, !labels.contains(where: { $0.name == l }) { label = nil }
            problem = nil
            round += 1
        } catch is CancellationError {} catch { problem = error.localizedDescription }
    }

    private func search() async {
        guard searching, let api = model.api else { found = nil; return }
        try? await Task.sleep(for: .milliseconds(250)) // until typing pauses
        if Task.isCancelled { return }
        do { found = try await api.search(query, label: label); problem = nil } catch is CancellationError {} catch { problem = error.localizedDescription }
    }
}

/// One event in a list.
struct EventRow: View {
    let event: DoggofonEvent
    let detail: String
    var body: some View {
        HStack(spacing: 12) {
            Circle().fill(Color.tone(event.tone)).frame(width: 10, height: 10)
            VStack(alignment: .leading, spacing: 2) {
                Text(event.title).font(.body.weight(.semibold))
                Text(detail).font(.footnote).foregroundStyle(Color.quiet)
                Tags(labels: event.labels)
            }
            Spacer()
            if event.clip { Image(systemName: "play.circle.fill").font(.title2).foregroundStyle(Color.main).accessibilityLabel(L("session.play")) }
        }
        .padding(.vertical, 12).contentShape(.rect)
    }
}

struct Figures: View {
    let summary: Summary
    var others: [OtherSound] = []
    var body: some View {
        let s = summary
        LazyVGrid(columns: [GridItem(.adaptive(minimum: 130), alignment: .leading)], alignment: .leading, spacing: 12) {
            item("session.longestCalm", duration(s.longestCalm))
            item("session.sounds", L("session.times", "\(s.sounds.episodes)"))
            item("session.firstSound", s.firstSound < 0 ? L("session.none") : duration(s.firstSound))
            item("session.movement", duration(s.totals["moving"]?.seconds ?? 0))
            ForEach(others, id: \.name) { item($0.name, L("session.times", "\($0.count)")) }
            if s.unknown > 0 { item("session.unknown", duration(s.unknown)) }
        }
    }
    private func item(_ key: String, _ value: String) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(Texts.has(key) ? L(key) : key).font(.footnote).foregroundStyle(Color.quiet)
            Text(value).font(.headline).monospacedDigit()
        }
        .accessibilityElement(children: .combine)
    }
}

struct SessionView: View {
    @Environment(Model.self) private var model
    @Environment(\.dismiss) private var dismiss
    let id: Int64
    @State private var data: SessionDetail?
    @State private var problem: String?
    @State private var event: DoggofonEvent?
    @State private var deleting = false
    @State private var naming = false
    @State private var name = ""
    @State private var report: String?
    @State private var curves = false

    private var title: String { data.map { $0.name.isEmpty ? day($0.start) : $0.name } ?? "" }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                if let problem { Notice(text: problem) }
                if let data { content(data) } else if problem == nil { ProgressView().padding(60).frame(maxWidth: .infinity) }
            }
            .padding(.horizontal, 16).padding(.bottom, 24).frame(maxWidth: 700).frame(maxWidth: .infinity)
        }
        .background(Color.paper).page(title)
        .toolbar {
            if let data {
                Menu {
                    if let report { ShareLink(item: report) }
                    Button(L("session.rename"), systemImage: "pencil") { name = data.name; naming = true }
                    if data.end != nil {
                        Button(L(data.archived ? "archive.restore" : "archive.do"), systemImage: data.archived ? "tray.and.arrow.up" : "archivebox") { archive(!data.archived) }
                        Button(L("session.delete"), systemImage: "trash", role: .destructive) { deleting = true }
                    }
                } label: { Image(systemName: "ellipsis").accessibilityLabel(L("session.more")) }
            }
        }
        .alert(L("session.deleteTitle"), isPresented: $deleting) {
            Button(L("session.delete"), role: .destructive) {
                Task { do { try await model.api?.deleteSession(id); dismiss() } catch { problem = error.localizedDescription } }
            }
            Button(L("cancel"), role: .cancel) {}
        } message: { Text(L("session.deleteText", data.map { day($0.start) } ?? "")) }
        .alert(L("session.rename"), isPresented: $naming) {
            TextField(L("session.namePlaceholder"), text: $name)
            Button(L("save"), action: rename)
            Button(L("cancel"), role: .cancel) {}
        }
        .task {
            repeat {
                await load()
                try? await Task.sleep(for: .seconds(5))
            } while !Task.isCancelled && data?.end == nil
        }
        .sheet(item: $event, onDismiss: { Task { await load() } }) { EventSheet(event: $0, session: id) }
    }

    @ViewBuilder private func content(_ d: SessionDetail) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            PageTitle(title)
            Text("\(d.name.isEmpty ? "" : day(d.start) + " · ")\(clock(d.start)) – \(d.end.map { clock($0) } ?? L("session.running")) · \(duration(d.summary.seconds))").foregroundStyle(Color.quiet)
        }
        VStack(alignment: .leading, spacing: 14) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Text("\(d.summary.percent) %").font(.system(size: 54, weight: .heavy, design: .rounded)).monospacedDigit()
                Text(L("session.calmWord")).font(.title3.weight(.semibold))
                Help(text: L("session.helpCalm"))
            }
            let end = d.end ?? d.start.addingTimeInterval(Double(d.summary.seconds))
            VStack(spacing: 6) {
                Band(session: d, end: end)
                HStack { Text(clock(d.start)); Spacer(); Text(clock(d.start.addingTimeInterval(end.timeIntervalSince(d.start) / 2))); Spacer(); Text(clock(end)) }.font(.caption).foregroundStyle(Color.quiet).monospacedDigit()
            }
            if !d.headline.isEmpty { Text(d.headline).font(.heading(.title3)) }
            if let text = settled(d) { HStack(spacing: 0) { Text(text); Help(text: L("session.settledHelp")) } }
        }
        .cardStyle()
        VStack(alignment: .leading, spacing: 16) {
            Text(L("session.events")).font(.heading(.title3))
            Story(session: d) { event = $0 }
        }
        .cardStyle()
        Figures(summary: d.summary, others: d.others).cardStyle()
        details(d)
        DisclosureGroup(L("session.curves"), isExpanded: $curves) { SessionTimeline(session: d).padding(.top, 14) }.font(.headline).tint(Color.ink).cardStyle()
    }

    private func settled(_ d: SessionDetail) -> String? {
        switch d.summary.settled ?? -1 {
        case 0: L("session.settledAtOnce")
        case let n where n > 0: L("session.settled", duration(n), clock(d.start.addingTimeInterval(Double(n))))
        default: d.summary.restless == true ? L(d.end == nil ? "session.restlessYet" : "session.restless") : nil
        }
    }

    private static let symbols = ["phone": "iphone", "camera": "video", "film": "film"]

    @ViewBuilder private func details(_ d: SessionDetail) -> some View {
        let v = d.details
        HStack(spacing: 0) { Text(L("details.title")).font(.heading(.title3)); Help(text: L("details.help")) }
        VStack(spacing: 0) {
            ForEach(v.cameras) { c in
                line(Self.symbols[c.icon ?? ""] ?? "video", c.name, [c.kindName ?? "", count("events", c.events), c.missing > 0 ? L("details.missing", duration(c.missing)) : ""], L("details.signal", "\(c.signal)"))
                Divider()
            }
            if d.target > 0 {
                line("target", L("details.training"), [L("details.lasted", duration(d.summary.seconds))], duration(d.target))
                Divider()
            }
            line("film", count("clips", v.clips), [v.until.map { L("details.until", day($0)) } ?? "", v.kept > 0 ? count("kept", v.kept) : ""], v.clips > 0 ? ByteCountFormatter.string(fromByteCount: v.bytes, countStyle: .file) : "")
        }
        .padding(.horizontal, 16).background(Color.card, in: .rect(cornerRadius: 18))
    }

    private func count(_ key: String, _ n: Int) -> String { L("details.\(key)_\(n == 1 ? "one" : "other")", "\(n)") }

    private func line(_ icon: String, _ title: String, _ text: [String], _ value: String) -> some View {
        HStack(spacing: 12) {
            Image(systemName: icon).foregroundStyle(Color.quiet).frame(width: 26).accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 2) {
                Text(title).font(.body.weight(.semibold))
                Text(text.filter { !$0.isEmpty }.joined(separator: " · ")).font(.footnote).foregroundStyle(Color.quiet)
            }
            Spacer()
            Text(value).font(.subheadline.weight(.semibold)).monospacedDigit()
        }
        .padding(.vertical, 12).accessibilityElement(children: .combine)
    }

    private func load() async {
        do { data = try await model.api?.session(id); if data?.end != nil { report = try await model.api?.report(id) }; problem = nil } catch is CancellationError {} catch { problem = error.localizedDescription }
    }

    private func archive(_ on: Bool) {
        Task { do { try await model.api?.archive(id, on); if on { dismiss() } else { await load() } } catch { problem = error.localizedDescription } }
    }

    private func rename() {
        Task { do { try await model.api?.nameSession(id, name); await load() } catch { problem = error.localizedDescription } }
    }
}

/// Sounds, movement and loudness over the whole session, one group per camera.
struct SessionTimeline: View {
    let session: SessionDetail

    var body: some View {
        let end = session.end ?? session.start.addingTimeInterval(Double(session.summary.seconds))
        VStack(alignment: .leading, spacing: 14) {
            ForEach(session.cameras.sorted { $0.value < $1.value }, id: \.key) { id, name in
                VStack(alignment: .leading, spacing: 6) {
                    if session.cameras.count > 1 { Text(name).font(.subheadline.weight(.semibold)) }
                    let events = marks(of: id)
                    let samples = session.samples.filter { $0.camera == id && $0.level > -99 }
                    lane("session.sounds", 26, id, events, end) { g, size, x in marks(g, size, x, events.filter { $0.tone == "sound" }, .sound) }
                    lane("session.movement", 26, id, events, end) { g, size, x in marks(g, size, x, events.filter { $0.tone == "motion" }, .motion) }
                    if !session.others.isEmpty {
                        lane("session.others", 26, id, events, end) { g, size, x in marks(g, size, x, events.filter { $0.tone == "other" }, .other) }
                    }
                    lane("session.level", 60, id, events, end) { g, size, x in
                        var path = Path(), last: Date?
                        for s in samples {
                            let p = CGPoint(x: x(s.at), y: size.height * (1 - (min(-5, max(-70, s.level)) + 70) / 65))
                            // A hole in the samples stays a hole in the line.
                            if let l = last, s.at.timeIntervalSince(l) < 25 { path.addLine(to: p) } else { path.move(to: p) }
                            last = s.at
                        }
                        g.stroke(path, with: .color(.quiet), lineWidth: 1.5)
                    }
                }
            }
            HStack { Text(clock(session.start)); Spacer(); Text(clock(end)) }.font(.caption).foregroundStyle(Color.quiet).monospacedDigit()
            if session.events.contains(where: \.gap) {
                Label { Text(L("session.gap")) } icon: { RoundedRectangle(cornerRadius: 3).fill(Color.gap.opacity(0.55)).frame(width: 18, height: 12) }.font(.caption).foregroundStyle(Color.quiet)
            }
        }
        .accessibilityHidden(true) // the list below says the same
    }

    /// When one camera noticed something. Others may have noticed the same at their own time.
    private struct Mark { let start, end: Date; let tone: String; let gap: Bool }

    private func marks(of camera: String) -> [Mark] {
        session.events.flatMap { e in
            (e.parts ?? [EventPart(camera: e.camera, start: e.start, end: e.end)]).filter { $0.camera == camera }.map { Mark(start: $0.start, end: $0.end, tone: e.tone, gap: e.gap) }
        }
    }

    private func lane(_ key: String, _ height: CGFloat, _ camera: String, _ events: [Mark], _ end: Date,
                      draw: @escaping (GraphicsContext, CGSize, @escaping (Date) -> CGFloat) -> Void) -> some View {
        VStack(alignment: .leading, spacing: 3) {
            Text(L(key)).font(.caption).foregroundStyle(Color.quiet)
            Canvas { g, size in
                let span = max(1, end.timeIntervalSince(session.start))
                let x = { (d: Date) in size.width * min(1, max(0, d.timeIntervalSince(session.start) / span)) }
                var blind = events.filter(\.gap).map { (x($0.start), x($0.end)) }
                // A camera that joined late saw nothing before that; an empty lane would look calm.
                let first = (session.samples.filter { $0.camera == camera }.map(\.at) + events.map(\.start)).min() ?? end
                if first.timeIntervalSince(session.start) > 15 { blind.append((0, x(first))) }
                var gaps = Path() // one shape, so overlapping gaps look the same
                for (a, b) in blind { gaps.addRect(CGRect(x: a, y: 0, width: max(2, b - a), height: size.height)) }
                g.fill(gaps, with: .color(.gap.opacity(0.55)))
                draw(g, size, x)
            }
            .frame(height: height).background(Color.rail).clipShape(.rect(cornerRadius: 6))
        }
    }

    private func marks(_ g: GraphicsContext, _ size: CGSize, _ x: (Date) -> CGFloat, _ list: [Mark], _ tone: Color) {
        for e in list { g.fill(Path(roundedRect: CGRect(x: x(e.start), y: 3, width: max(4, x(e.end) - x(e.start)), height: size.height - 6), cornerRadius: 3), with: .color(tone)) }
    }
}
