import SwiftUI
import WidgetKit

@main
struct DoggofonFace: Widget {
    var body: some WidgetConfiguration {
        StaticConfiguration(kind: "state", provider: Provider()) { FaceView(now: $0).containerBackground(.clear, for: .widget) }
            .configurationDisplayName("Doggofon").description(L("face.text"))
            .supportedFamilies([.accessoryRectangular, .accessoryCircular, .accessoryCorner, .accessoryInline])
    }
}

/// What was known at a time. The watch decides how often it asks, so that time is always shown.
struct Known: TimelineEntry {
    var date: Date
    var at: Date
    var text: String
    var symbol: String
    var color: Color
    var run: SessionDetail?

    static func unknown(_ text: String, at: Date = .now) -> Known { Known(date: .now, at: at, text: text, symbol: "wifi.slash", color: .gap) }
}

struct Provider: TimelineProvider {
    /// After this the last state says nothing about now.
    private static let old: TimeInterval = 45 * 60

    func placeholder(in context: Context) -> Known { Known(date: .now, at: .now, text: L("status.resting"), symbol: "dog.fill", color: .calm) }

    func getSnapshot(in context: Context, completion: @escaping @Sendable (Known) -> Void) {
        if context.isPreview { return completion(placeholder(in: context)) }
        Task { completion(await Self.ask()) }
    }

    func getTimeline(in context: Context, completion: @escaping @Sendable (Timeline<Known>) -> Void) {
        Task {
            let now = await Self.ask()
            var later = Known.unknown(L("face.offline"), at: now.at)
            later.date = now.at.addingTimeInterval(Self.old)
            // Barking is soon over, so that is looked at again earlier.
            completion(Timeline(entries: [now, later], policy: .after(.now.addingTimeInterval(now.color == .sound ? 5 * 60 : 15 * 60))))
        }
    }

    private static func ask() async -> Known {
        guard let c = Keychain.load() else { return .unknown(L("face.signIn")) }
        let api = API(credentials: c)
        do {
            let s = try await api.state()
            Texts.dog = s.dog
            guard let run = s.session else { return Known(date: .now, at: .now, text: L("face.pause"), symbol: "pause.fill", color: .gap) }
            let (symbol, color): (String, Color) = switch s.mood.tone {
            case "sound": ("speaker.wave.3.fill", .sound)
            case "motion": ("pawprint.fill", .motion)
            case "calm": ("dog.fill", .calm)
            default: ("questionmark", .gap)
            }
            return Known(date: .now, at: .now, text: s.mood.text, symbol: symbol, color: color, run: try? await api.session(run.id))
        } catch { return .unknown(L("face.offline")) }
    }
}

struct FaceView: View {
    @Environment(\.widgetFamily) private var family
    let now: Known

    var body: some View {
        let short = "\(now.text), \(clock(now.at))"
        switch family {
        case .accessoryInline: Label(short, systemImage: now.symbol)
        case .accessoryCorner: icon.font(.title2).widgetLabel(short)
        case .accessoryCircular:
            ZStack {
                AccessoryWidgetBackground()
                VStack(spacing: 1) { icon.font(.system(size: 17, weight: .semibold)); Text(clock(now.at)).font(.system(size: 11, weight: .medium, design: .rounded)).monospacedDigit().minimumScaleFactor(0.7) }.padding(4)
            }
            .accessibilityElement(children: .ignore).accessibilityLabel(short)
        default:
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 5) { icon.font(.footnote); Text(now.text).font(.system(.headline, design: .rounded, weight: .bold)).lineLimit(1).minimumScaleFactor(0.65) }
                Text(L("face.at", clock(now.at))).font(.caption2).foregroundStyle(.secondary).monospacedDigit()
                if let run = now.run { Band(session: run, end: now.at, height: 10).clipShape(.rect(cornerRadius: 3)) }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    private var icon: some View { Image(systemName: now.symbol).foregroundStyle(now.color).widgetAccentable().accessibilityHidden(true) }
}
