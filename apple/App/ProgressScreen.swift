import Charts
import SwiftUI

/// The training plan, how being alone develops, and what may set the dog off.
struct ProgressScreen: View {
    @Environment(Model.self) private var model
    @State private var data: Progress?
    @State private var training: Training?
    @State private var problem: String?
    @State private var range = Range.months3
    @State private var busy = false
    @State private var editing = false

    private enum Range: String, CaseIterable {
        case weeks4, months3, all
        var days: Double { switch self { case .weeks4: 28; case .months3: 92; case .all: .infinity } }
    }

    private var points: [Point] { data?.sessions.filter { -$0.start.timeIntervalSinceNow < range.days * 86400 } ?? [] }
    private var weeks: [Week] {
        guard let first = points.first?.start else { return [] }
        return data?.weeks.filter { $0.start.addingTimeInterval(7 * 86400) > first } ?? []
    }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    PageTitle(L("progress.title"))
                    if let problem { Notice(text: problem) }
                    if let training { plan(training) }
                    if let data {
                        if data.sessions.isEmpty {
                            ContentUnavailableView(L("progress.empty"), systemImage: "chart.line.uptrend.xyaxis", description: Text(L("progress.emptyText")))
                        } else { curves; triggers(data) }
                    } else if problem == nil { ProgressView().padding(60).frame(maxWidth: .infinity) }
                }
                .padding(.horizontal, 16).padding(.bottom, 24).frame(maxWidth: 700).frame(maxWidth: .infinity)
            }
            .background(Color.paper).page(L("progress.title")).refreshable { await load() }
            .task(id: model.state?.session?.id) { await load() }
            .sheet(isPresented: $editing) { GoalSheet(goal: training?.goal ?? 0) { training = $0 } }
        }
    }

    // MARK: training

    @ViewBuilder private func plan(_ t: Training) -> some View {
        let alone = model.state?.session != nil
        VStack(alignment: .leading, spacing: 12) {
            HStack {
                HStack(spacing: 0) { Text(L("training.title")).font(.heading(.title3)); Help(text: L("training.help")) }
                Spacer()
                Button { editing = true } label: { Label("\(L("training.goal")): \(duration(t.goal))", systemImage: "pencil") }.buttonStyle(.bordered).accessibilityHint(L("training.goalEdit"))
            }
            VStack(alignment: .leading, spacing: 0) {
                Text(L("training.next")).font(.subheadline).foregroundStyle(Color.quiet)
                Text(duration(t.next)).font(.heading(.largeTitle))
            }
            .accessibilityElement(children: .combine)
            Text(alone ? L("training.running") : L("training.reason." + t.reason))
            if t.best > 0 { Text(L("training.best", duration(t.best))).font(.subheadline).foregroundStyle(Color.quiet) }
            Button { start(t.next) } label: { Label(L("training.start"), systemImage: "door.left.hand.closed") }.buttonStyle(MainButton()).disabled(alone || busy || model.state == nil)
        }
        .cardStyle()
        if !t.trials.isEmpty {
            Text(L("training.last")).font(.heading(.title3))
            let last = t.trials.prefix(5)
            VStack(spacing: 0) {
                ForEach(last) { v in
                    Button { model.open(session: v.id) } label: { trial(v) }.buttonStyle(.plain)
                    if v.id != last.last?.id { Divider() }
                }
            }
            .padding(.horizontal, 16).background(Color.card, in: .rect(cornerRadius: 18))
        }
    }

    private func trial(_ v: Trial) -> some View {
        let loud = v.first >= 0 && v.first < v.target, early = !loud && Double(v.lasted) < Double(v.target) * 0.95
        return HStack(spacing: 12) {
            Circle().fill(loud ? Color.sound : early ? .gap : .calm).frame(width: 10, height: 10)
            VStack(alignment: .leading, spacing: 2) {
                Text(L("training.target", duration(v.target))).font(.body.weight(.semibold))
                Text("\(day(v.start)) · \(loud ? L("training.sound", duration(v.first)) : L(early ? "training.early" : "training.ok"))").font(.footnote).foregroundStyle(Color.quiet)
            }
            Spacer()
            Image(systemName: "chevron.right").foregroundStyle(Color.quiet)
        }
        .padding(.vertical, 12).contentShape(.rect)
    }

    private func start(_ target: Int) {
        guard let api = model.api else { return }
        busy = true
        Task {
            defer { busy = false }
            do { _ = try await api.setAlone(true, target: target); problem = nil; model.tab = .home } catch { problem = error.localizedDescription }
        }
    }

    // MARK: curves

    @ViewBuilder private var curves: some View {
        Picker(L("progress.range"), selection: $range) { ForEach(Range.allCases, id: \.self) { Text(L("progress." + $0.rawValue)).tag($0) } }.pickerStyle(.segmented)
        if points.isEmpty { Text(L("progress.none")).foregroundStyle(Color.quiet) } else {
            // What nobody can say has no dot.
            let known = points.filter { $0.settled != nil }
            if !known.isEmpty {
                Curve(title: L("progress.settled"), help: L("progress.settledHelp"), points: known, weeks: weeks.filter { $0.settled != nil }, value: { $0.settled ?? 0 }, median: { $0.settled ?? 0 }, open: { $0.restless == true }, openName: L("progress.restless"))
            }
            Curve(title: L("progress.quiet"), help: L("progress.quietHelp"), points: points, weeks: weeks, value: \.quiet, median: \.quiet, open: \.silent, openName: L("progress.silent"))
            Curve(title: L("progress.calm"), help: L("progress.calmHelp"), points: points, weeks: weeks, value: \.percent, median: \.percent, share: true)
        }
    }

    // MARK: triggers

    private func triggers(_ d: Progress) -> some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 0) { Text(L("progress.triggers")).font(.heading(.title3)); Help(text: L("progress.triggersHelp")) }
            if d.sounds == 0 { Text(L("progress.noSounds")).foregroundStyle(Color.quiet) }
            else if d.triggers.isEmpty { Text(L("progress.noTriggers")).foregroundStyle(Color.quiet) }
            else { bars(d.triggers + (d.unclear > 0 ? [LabelCount(name: L("progress.unclear"), count: d.unclear)] : []), of: d.sounds) }
            if !d.labels.isEmpty {
                Text(L("progress.labelled")).font(.headline)
                bars(d.labels, of: d.sounds)
            }
        }
        .cardStyle()
    }

    private func bars(_ list: [LabelCount], of all: Int) -> some View {
        ForEach(list, id: \.name) { v in
            VStack(spacing: 5) {
                HStack { Text(v.name); Spacer(); Text(L("progress.share", "\(v.count)", "\(all)")).font(.subheadline).foregroundStyle(Color.quiet) }
                GeometryReader { g in
                    Capsule().fill(Color.rail).overlay(alignment: .leading) { Capsule().fill(Color.other).frame(width: g.size.width * min(1, Double(v.count) / Double(max(1, all)))) }
                }
                .frame(height: 8)
            }
            .accessibilityElement(children: .combine)
        }
    }

    private func load() async {
        guard let api = model.api else { return }
        do { (data, training) = try await (api.progress(), api.training()); problem = nil } catch is CancellationError {} catch { problem = error.localizedDescription }
    }
}

/// One value per recording over time, with the median of each week as a line.
private struct Curve: View {
    @Environment(Model.self) private var model
    let title, help: String
    let points: [Point]
    let weeks: [Week]
    let value: (Point) -> Int
    let median: (Week) -> Int
    var share = false
    /// The value is only a lower limit there.
    var open: (Point) -> Bool = { _ in false }
    var openName = ""
    @State private var at: Date?

    private var near: Point? { at.flatMap { d in points.min { abs($0.start.timeIntervalSince(d)) < abs($1.start.timeIntervalSince(d)) } } }
    private func word(_ v: Int) -> String { share ? "\(v) %" : duration(v) }

    /// Steps people would choose, at most four.
    private var ticks: [Int] {
        if share { return [0, 25, 50, 75, 100] }
        let top = max(1, points.map(value).max() ?? 1)
        let step = [10, 30, 60, 120, 300, 600, 900, 1800, 3600, 7200, 14400].first { Double(top) / Double($0) <= 4 } ?? 28800
        return Array(stride(from: 0, through: (top + step - 1) / step * step, by: step))
    }
    private var span: ClosedRange<Date> {
        let all = points.map(\.start)
        return all.min()!.addingTimeInterval(-43200) ... all.max()!.addingTimeInterval(43200)
    }
    /// The middle of the week, but not where there is no recording yet.
    private func middle(_ w: Week) -> Date {
        min(points.map(\.start).max()!, max(points.map(\.start).min()!, w.start.addingTimeInterval(3.5 * 86400)))
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 0) { Text(title).font(.headline); Help(text: help) }
            // Fixed height, so that nothing jumps while a finger moves over the chart.
            Group {
                if let p = near {
                    Button { model.open(session: p.id) } label: { Text("\(p.name.isEmpty ? day(p.start) : p.name) · \(word(value(p))) \(Image(systemName: "chevron.right"))") }
                } else { Text(" ") }
            }
            .font(.subheadline.weight(.semibold)).lineLimit(1)
            Chart {
                ForEach(weeks) { w in
                    LineMark(x: .value("week", middle(w)), y: .value("median", median(w))).foregroundStyle(Color.calm).lineStyle(.init(lineWidth: 2, lineJoin: .round))
                }
                if let near { RuleMark(x: .value("day", near.start)).foregroundStyle(Color.gap.opacity(0.5)) }
                ForEach(points) { p in
                    PointMark(x: .value("day", p.start), y: .value("value", value(p)))
                        .symbol { dot(open: open(p)) }
                        .accessibilityLabel(p.name.isEmpty ? day(p.start) : p.name).accessibilityValue(word(value(p)))
                }
            }
            .chartXScale(domain: span).chartYScale(domain: 0 ... (ticks.last ?? 1))
            .chartYAxis { AxisMarks(position: .leading, values: ticks) { v in AxisGridLine(); AxisValueLabel { if let n = v.as(Int.self) { Text(word(n)) } } } }
            .chartXAxis { AxisMarks(values: .automatic(desiredCount: 4)) { _ in AxisValueLabel(format: .dateTime.day().month(.abbreviated)) } }
            .chartXSelection(value: $at)
            .frame(height: 190)
            Flow(spacing: 14) {
                key(L("progress.one")) { dot(open: false) }
                if points.contains(where: open) { key(openName) { dot(open: true) } }
                if weeks.count > 1 { key(L("progress.week")) { Capsule().fill(Color.calm).frame(width: 18, height: 2) } }
            }
        }
        .cardStyle()
    }

    private func dot(open: Bool) -> some View {
        Circle().fill(open ? Color.card : .calm).stroke(open ? Color.calm : .card, lineWidth: 2).frame(width: 10, height: 10)
    }

    private func key(_ text: String, @ViewBuilder mark: () -> some View) -> some View {
        HStack(spacing: 6) { mark(); Text(text) }.font(.caption).foregroundStyle(Color.quiet)
    }
}

private struct GoalSheet: View {
    @Environment(Model.self) private var model
    @Environment(\.dismiss) private var dismiss
    let goal: Int
    let done: (Training) -> Void
    @State private var hours = 0
    @State private var minutes = 0
    @State private var problem: String?

    var body: some View {
        NavigationStack {
            VStack(alignment: .leading, spacing: 16) {
                if let problem { Notice(text: problem) }
                Text(L("training.goalText"))
                HStack(spacing: 0) {
                    wheel($hours, 0 ... 12, 1, "unit.h", L("training.hours"))
                    wheel($minutes, 0 ... 55, 5, "unit.min", L("training.minutes"))
                }
                Spacer()
            }
            .padding(16).background(Color.paper)
            .navigationTitle(L("training.goalEdit")).navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button(L("cancel")) { dismiss() } }
                ToolbarItem(placement: .confirmationAction) { Button(L("save"), action: save).disabled(hours + minutes == 0) }
            }
        }
        .presentationDetents([.medium])
        .onAppear { hours = goal / 3600; minutes = goal % 3600 / 300 * 5 }
    }

    private func wheel(_ value: Binding<Int>, _ range: ClosedRange<Int>, _ step: Int, _ unit: String, _ name: String) -> some View {
        Picker(name, selection: value) { ForEach(Array(stride(from: range.lowerBound, through: range.upperBound, by: step)), id: \.self) { Text("\($0) \(L(unit))").tag($0) } }.pickerStyle(.wheel)
    }

    private func save() {
        guard let api = model.api else { return }
        Task { do { done(try await api.setGoal(hours * 3600 + minutes * 60)); dismiss() } catch { problem = error.localizedDescription } }
    }
}
