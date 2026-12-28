import ActivityKit
import SwiftUI
import WidgetKit

@main
struct DoggofonWidgets: WidgetBundle {
    var body: some Widget { DoggofonLiveActivity() }
}

struct DoggofonLiveActivity: Widget {
    var body: some WidgetConfiguration {
        ActivityConfiguration(for: DoggofonAttributes.self) { c in
            LockScreen(context: c).activityBackgroundTint(.card).activitySystemActionForegroundColor(.ink)
        } dynamicIsland: { c in
            let m = Moment(c)
            return DynamicIsland {
                DynamicIslandExpandedRegion(.leading, priority: 1) {
                    HStack(spacing: 12) {
                        Badge(moment: m, size: 40)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(m.text).font(.headline).lineLimit(1).minimumScaleFactor(0.8)
                            Text(m.detail).font(.caption).foregroundStyle(.secondary)
                        }
                    }
                    .padding(.leading, 4)
                }
                DynamicIslandExpandedRegion(.trailing) {
                    Alone(context: c).font(.headline).frame(maxWidth: 80, minHeight: 40, alignment: .trailing).padding(.trailing, 4)
                }
            } compactLeading: {
                Image(systemName: m.symbol).foregroundStyle(m.color)
            } compactTrailing: {
                Alone(context: c).font(.caption.weight(.semibold)).frame(maxWidth: 54)
            } minimal: {
                Image(systemName: m.symbol).foregroundStyle(m.color)
            }
            .keylineTint(m.color)
        }
    }
}

/// What to show. Without news for a while nothing is known, so the last state is not repeated.
struct Moment {
    let text, detail, symbol: String
    let color: Color

    init(_ c: ActivityViewContext<DoggofonAttributes>) {
        let s = c.state
        if s.end > 0 {
            (text, detail, symbol, color) = (s.text, L("home.since", clock(Date(timeIntervalSince1970: s.end))), "house.fill", .calm)
        } else if c.isStale {
            (text, detail, symbol, color) = (L("live.stale"), L("live.staleText"), "wifi.slash", .gap)
        } else {
            text = s.text
            detail = L("home.since", clock(Date(timeIntervalSince1970: s.since)))
            switch s.tone {
            case "sound": (symbol, color) = ("speaker.wave.3.fill", .sound)
            case "motion": (symbol, color) = ("pawprint.fill", .motion)
            case "calm": (symbol, color) = ("dog.fill", .calm)
            default: (symbol, color) = ("questionmark", .gap)
            }
        }
    }
}

private struct Badge: View {
    let moment: Moment
    let size: CGFloat
    var body: some View {
        Image(systemName: moment.symbol).font(.system(size: size * 0.42, weight: .semibold)).foregroundStyle(moment.color == .calm ? Color.onMain : .white)
            .frame(width: size, height: size).background(moment.color, in: .circle).accessibilityHidden(true)
    }
}

/// How long the dog has been alone, counting by itself.
private struct Alone: View {
    let context: ActivityViewContext<DoggofonAttributes>
    var body: some View {
        let start = context.attributes.startDate
        Group {
            if context.state.end > 0 {
                Text(duration(Int(context.state.end - context.attributes.start)))
            } else {
                Text(timerInterval: start ... start.addingTimeInterval(24 * 3600), countsDown: false)
            }
        }
        .monospacedDigit().multilineTextAlignment(.trailing).lineLimit(1).minimumScaleFactor(0.7)
    }
}

private struct LockScreen: View {
    let context: ActivityViewContext<DoggofonAttributes>
    var body: some View {
        let m = Moment(context)
        HStack(spacing: 14) {
            Badge(moment: m, size: 48)
            VStack(alignment: .leading, spacing: 2) {
                Text(m.text).font(.title3.weight(.semibold)).foregroundStyle(Color.ink).lineLimit(2).minimumScaleFactor(0.8)
                Text(m.detail).font(.subheadline).foregroundStyle(Color.quiet)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            VStack(alignment: .trailing, spacing: 2) {
                Alone(context: context).font(.title3.weight(.semibold)).foregroundStyle(Color.ink)
                Text(L("live.alone")).font(.subheadline).foregroundStyle(Color.quiet)
            }
            .frame(maxWidth: 100, alignment: .trailing)
        }
        .padding(16)
    }
}
