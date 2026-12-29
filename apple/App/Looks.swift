import SwiftUI

// How a state and its cameras look, the same on iPhone and Apple Watch.

extension LiveState {
    /// The picked camera, else the one on which something is happening.
    func shown(_ pick: String?) -> Camera? {
        here.first { $0.id == pick } ?? cameras.first { $0.id == focus } ?? cameras.first { $0.picture && $0.dog } ?? cameras.first(where: \.picture) ?? here.first ?? cameras.first
    }

    /// Those that show something, or did until just now.
    var here: [Camera] { cameras.filter { !$0.off || $0.lost == true } }
}

extension Camera {
    /// Nothing comes from it at all.
    var off: Bool { !picture && !sound }

    /// What it notices right now, in words and color.
    @MainActor var status: (String, Color) {
        if off { return (L(lost == true ? "status.lost" : "status.unknown"), .gap) }
        if !heard.isEmpty { return (heardName, .sound) }
        if !picture { return (L("status.blind"), .gap) }
        if !sound { return (L("status.deaf"), .gap) }
        return (L("status." + activity), ["moving", "motion"].contains(activity) ? .motion : activity == "resting" ? .calm : .gap)
    }
}

struct StateLine: View {
    let camera: Camera
    var body: some View { HStack(spacing: 6) { Circle().fill(camera.status.1).frame(width: 9, height: 9); Text(camera.status.0) } }
}

/// How full a filming device is; nothing for cameras that do not say it.
struct BatteryLabel: View {
    let camera: Camera
    /// Small and on a plate of its own, to lie on a picture.
    var onPicture = false

    var body: some View {
        if let b = camera.battery {
            HStack(spacing: 4) {
                Image(systemName: b.charging ? "battery.100percent.bolt" : "battery.\(b.level > 87 ? 100 : b.level > 62 ? 75 : b.level > 37 ? 50 : b.level > 12 ? 25 : 0)percent")
                Text("\(b.level) %").monospacedDigit()
            }
            .font((onPicture ? Font.caption2 : .subheadline).weight(b.low || onPicture ? .semibold : .regular)).foregroundStyle(b.low ? Color.ink : onPicture ? .white : .quiet).fixedSize()
            .padding(.horizontal, onPicture ? 6 : b.low ? 8 : 0).padding(.vertical, b.low || onPicture ? 2 : 0).background(b.low ? Color.badBack : onPicture ? .black.opacity(0.65) : .clear, in: .capsule)
            .accessibilityElement(children: .ignore).accessibilityLabel(L(b.charging ? "status.charging" : b.low ? "status.batteryLow" : "status.battery", "\(b.level) %"))
        }
    }
}

/// The whole time in one strip, all cameras together: calm unless something lies on it.
struct Band: View {
    let session: SessionDetail
    let end: Date
    var height: CGFloat = 34

    var body: some View {
        Canvas { g, size in
            let span = max(1, end.timeIntervalSince(session.start))
            let x = { (d: Date) in size.width * min(1, max(0, d.timeIntervalSince(session.start) / span)) }
            func paint(_ g: GraphicsContext, _ list: [DoggofonEvent], _ tone: Color) {
                for e in list { g.fill(Path(CGRect(x: x(e.start), y: 0, width: max(3, x(e.end) - x(e.start)), height: size.height)), with: .color(tone)) }
            }
            // A camera that joined late saw nothing before that; an empty strip would look calm.
            for id in session.cameras.keys {
                let first = (session.samples.filter { $0.camera == id }.map(\.at) + session.events.filter { $0.camera == id }.map(\.start)).min() ?? end
                if first.timeIntervalSince(session.start) > 15 { g.fill(Path(CGRect(x: 0, y: 0, width: x(first), height: size.height)), with: .color(.gap)) }
            }
            paint(g, session.events.filter(\.gap), .gap)
            for (tone, color) in [("motion", Color.motion), ("other", .other), ("sound", .sound)] { paint(g, session.events.filter { !$0.gap && $0.tone == tone }, color) }
        }
        .frame(height: height).background(Color.band).clipShape(.rect(cornerRadius: 8)).accessibilityHidden(true)
    }
}
