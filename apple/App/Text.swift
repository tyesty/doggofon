import SwiftUI

/// Looks up a text by key; keys from the server ("kind.bark") work the same way.
enum Texts {
    /// The dog's name as the server last said it; stands for {dog} in the texts.
    static var dog: String {
        get { UserDefaults.standard.string(forKey: "dog").flatMap { $0.isEmpty ? nil : $0 } ?? Bundle.main.localizedString(forKey: "yourDog", value: nil, table: nil) }
        set { if newValue != UserDefaults.standard.string(forKey: "dog") { UserDefaults.standard.set(newValue, forKey: "dog") } }
    }
    static func text(_ key: String, _ args: [CVarArg]) -> String {
        let s = Bundle.main.localizedString(forKey: key, value: nil, table: nil).replacing("{dog}", with: dog)
        return args.isEmpty ? s : String(format: s, arguments: args)
    }
    static func has(_ key: String) -> Bool { Bundle.main.localizedString(forKey: key, value: "\u{0}", table: nil) != "\u{0}" }
}

func L(_ key: String, _ args: CVarArg...) -> String { Texts.text(key, args) }

func duration(_ seconds: Int) -> String {
    let s = max(0, seconds), min = s / 60
    if s < 60 { return "\(s) \(L("unit.s"))" }
    if min < 10, s % 60 > 0 { return "\(min) \(L("unit.min")) \(s % 60) \(L("unit.s"))" }
    if min < 60 { return "\(min) \(L("unit.min"))" }
    return "\(min / 60) \(L("unit.h"))" + (min % 60 > 0 ? " \(min % 60) \(L("unit.min"))" : "")
}

func clock(_ d: Date, seconds: Bool = false) -> String {
    d.formatted(date: .omitted, time: seconds ? .standard : .shortened)
}

func day(_ d: Date) -> String { d.formatted(.dateTime.weekday(.wide).day().month(.wide)) }

/// The colors of the web interface.
extension Color {
    private static func pair(_ light: UInt32, _ dark: UInt32) -> Color {
        func parts(_ v: UInt32) -> (CGFloat, CGFloat, CGFloat) { (CGFloat(v >> 16 & 255) / 255, CGFloat(v >> 8 & 255) / 255, CGFloat(v & 255) / 255) }
        #if os(iOS)
        return Color(uiColor: UIColor { t in
            let (r, g, b) = parts(t.userInterfaceStyle == .dark ? dark : light)
            return UIColor(red: r, green: g, blue: b, alpha: 1)
        })
        #elseif os(watchOS)
        let (r, g, b) = parts(dark) // the watch is always dark
        return Color(.sRGB, red: r, green: g, blue: b)
        #else
        return Color(nsColor: NSColor(name: nil) { t in
            let (r, g, b) = parts(t.bestMatch(from: [.aqua, .darkAqua]) == .darkAqua ? dark : light)
            return NSColor(srgbRed: r, green: g, blue: b, alpha: 1)
        })
        #endif
    }
    static let paper = pair(0xf7f3eb, 0x0e1a29), card = pair(0xfffdf9, 0x17273b), ink = pair(0x102033, 0xf7f3eb), quiet = pair(0x5b6470, 0xa9b4c0)
    static let rail = pair(0xede5d8, 0x22344a), main = pair(0x102033, 0xe9dcc6), onMain = pair(0xf7f3eb, 0x102033)
    // The copper of the logo belongs to the sounds of the dog; nothing else uses it.
    static let calm = pair(0x102033, 0xd6c7b2), sound = pair(0xc9681a, 0xe0812f), motion = pair(0x2c74b3, 0x4a90cf)
    static let other = pair(0x9a4c8c, 0xb56baa)
    static let band = pair(0xd6c7b2, 0x3d5068)
    static let gap = pair(0x858c95, 0x7d8894), badBack = pair(0xfbe6d3, 0x3f2a1b)
}

extension Color {
    /// The color for a tone the server names.
    static func tone(_ name: String) -> Color {
        ["sound": sound, "motion": motion, "calm": calm, "other": other][name] ?? gap
    }
}

extension Font {
    /// Round letters for headings, like those of the logo.
    static func heading(_ style: TextStyle) -> Font { .system(style, design: .rounded, weight: .bold) }
}

struct MainButton: ButtonStyle {
    @Environment(\.isEnabled) private var enabled
    func makeBody(configuration: Configuration) -> some View {
        configuration.label.font(.heading(.headline)).frame(maxWidth: .infinity, minHeight: 56).foregroundStyle(Color.onMain)
            .background(Color.main, in: .rect(cornerRadius: 16)).opacity(enabled ? (configuration.isPressed ? 0.8 : 1) : 0.5)
    }
}

extension View {
    func cardStyle() -> some View { padding(16).frame(maxWidth: .infinity, alignment: .leading).background(Color.card, in: .rect(cornerRadius: 18)) }
}

#if os(iOS)
extension View {
    /// The bar with logo, name and tagline, the same on every page. The title of the page goes
    /// into its content (PageTitle); here it only names the way back.
    func page(_ title: String) -> some View {
        navigationTitle(title).navigationBarTitleDisplayMode(.inline).toolbar(removing: .title).toolbar {
            ToolbarItem(placement: .topBarLeading) { LogoMark() }.sharedBackgroundVisibility(.hidden)
        }
        // The colour of the page also after scrolling, else the logo stands out as a box.
        .toolbarBackground(Color.paper, for: .navigationBar)
        // Lists and plain pages begin at the same height.
        .contentMargins(.top, 14, for: .scrollContent)
    }
}

#endif

#if !os(watchOS)
struct PageTitle: View {
    let text: String
    var help: String?
    init(_ text: String, help: String? = nil) { self.text = text; self.help = help }
    var body: some View {
        HStack(spacing: 0) {
            Text(text).font(.system(size: 32, weight: .heavy, design: .rounded)).foregroundStyle(Color.ink).accessibilityAddTraits(.isHeader)
            if let help { Help(text: help) }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

#endif

#if os(iOS)
extension PageTitle {
    /// The same title above a list. A header, because rows have a least height that would push it down.
    var row: some View {
        Section {} header: { self.textCase(nil).listRowInsets(EdgeInsets()) }.listSectionSpacing(14)
    }
}

#endif

/// As wide as its content, up to a limit. A bar drops what is too wide for it, and some dogs have long names.
private struct AtMost: Layout {
    let width: CGFloat

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let full = subviews[0].sizeThatFits(.unspecified)
        return CGSize(width: min(full.width, width), height: full.height)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        subviews[0].place(at: CGPoint(x: bounds.minX, y: bounds.midY), anchor: .leading, proposal: ProposedViewSize(bounds.size))
    }
}

private struct LogoMark: View {
    @Environment(\.colorScheme) private var scheme
    /// Draws the line below the name again as soon as the server has said what the dog is called.
    @AppStorage("dog") private var dog = ""

    var body: some View {
        HStack(spacing: 11) {
            Image("Mark").resizable().frame(width: 46, height: 46).clipShape(.rect(cornerRadius: 10))
                // Room above the dog and none below: on light, where the plate does not show, the dog itself is centered.
                .offset(y: scheme == .light ? -2.9 : 0)
            // The name has letters of its own, which nothing else uses. Together they are as tall as the dog beside them.
            VStack(alignment: .leading, spacing: -2) {
                Text("Doggofon").font(.custom("Grandstander-ExtraBold", fixedSize: 25)).foregroundStyle(Color.ink)
                AtMost(width: 185) { Text(L("app.tagline")).font(.system(size: 14, weight: .semibold, design: .rounded)).lineLimit(1).minimumScaleFactor(0.8).foregroundStyle(Color.quiet).id(dog) }
            }
            .fixedSize().offset(y: 1.5)
        }
        .accessibilityElement(children: .ignore).accessibilityLabel("Doggofon")
    }
}

struct Notice: View {
    let text: String
    var body: some View { Text(text).font(.subheadline).padding(14).frame(maxWidth: .infinity, alignment: .leading).background(Color.badBack, in: .rect(cornerRadius: 14)) }
}

#if !os(watchOS)
/// Explanations stay behind a question mark.
struct Help: View {
    let text: String
    /// A button below the text, for something seldom needed.
    var action: String?
    var run: () -> Void = {}
    @State private var open = false
    var body: some View {
        Button { open = true } label: { Image(systemName: "questionmark.circle").frame(minWidth: 44, minHeight: 32).contentShape(.rect) }
            .buttonStyle(.plain).foregroundStyle(Color.quiet).accessibilityLabel(L("help"))
            .popover(isPresented: $open) {
                VStack(alignment: .leading, spacing: 12) {
                    Text(text).font(.subheadline)
                    if let action { Button(action) { open = false; run() }.buttonStyle(.bordered).tint(Color.ink) }
                }
                .padding().frame(width: 290).fixedSize(horizontal: false, vertical: true).presentationCompactAdaptation(.popover) }
    }
}
#endif
