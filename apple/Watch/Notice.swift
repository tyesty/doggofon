import SwiftUI
import UserNotifications
import WatchKit

/// A notification with a picture, as the wrist shows it.
final class NoticeController: WKUserNotificationHostingController<NoticeView> {
    private var notice: UNNotification?

    override var body: NoticeView { NoticeView(notice: notice) }

    override func didReceive(_ notification: UNNotification) {
        notice = notification
        // Something happened, so the watch face should know, too.
        WatchModel.shared.refreshFace()
    }
}

struct NoticeView: View {
    let notice: UNNotification?
    @State private var image: UIImage?
    @State private var missing = false

    var body: some View {
        let c = notice?.request.content
        VStack(alignment: .leading, spacing: 6) {
            if !missing {
                Color.card.aspectRatio(16 / 9, contentMode: .fit)
                    .overlay { if let image { Image(uiImage: image).resizable().scaledToFill() } else { ProgressView() } }
                    .clipShape(.rect(cornerRadius: 12)).accessibilityHidden(true)
            }
            Text(c?.title ?? "").font(.system(.title3, design: .rounded, weight: .heavy)).minimumScaleFactor(0.7)
            if let c, !c.body.isEmpty { Text(c.body).font(.footnote).foregroundStyle(.white.opacity(0.8)) }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .task(id: notice?.request.identifier) {
            guard let notice else { return }
            image = await Self.picture(notice)
            missing = image == nil
        }
    }

    /// The iPhone may have sent the picture along; otherwise the watch gets it itself.
    private static func picture(_ notice: UNNotification) async -> UIImage? {
        if let url = notice.request.content.attachments.first?.url, url.startAccessingSecurityScopedResource() {
            defer { url.stopAccessingSecurityScopedResource() }
            if let image = (try? Data(contentsOf: url)).flatMap(UIImage.init) { return image }
        }
        guard let r = NoticePicture.request(notice.request.content.userInfo), let (data, response) = try? await URLSession.shared.data(for: r),
              (response as? HTTPURLResponse)?.statusCode == 200 else { return nil }
        return UIImage(data: data)
    }
}

final class WatchDelegate: NSObject, WKApplicationDelegate, @preconcurrency UNUserNotificationCenterDelegate {
    func applicationDidFinishLaunching() {
        let center = UNUserNotificationCenter.current()
        center.delegate = self
        center.setNotificationCategories([UNNotificationCategory(identifier: "picture", actions: [
            UNNotificationAction(identifier: "live", title: L("status.watch"), options: .foreground),
        ], intentIdentifiers: [])])
    }

    func userNotificationCenter(_ center: UNUserNotificationCenter, willPresent notification: UNNotification,
                                withCompletionHandler done: @escaping (UNNotificationPresentationOptions) -> Void) {
        done([.banner, .sound])
    }

    /// Whoever taps a notification with a picture wants to see what happens now.
    func userNotificationCenter(_ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse,
                                withCompletionHandler done: @escaping () -> Void) {
        if response.actionIdentifier != UNNotificationDismissActionIdentifier, let camera = response.notification.request.content.userInfo["camera"] as? String {
            WatchModel.shared.watch(camera)
        }
        done()
    }
}
