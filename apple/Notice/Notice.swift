import UserNotifications

/// Gets the picture of a notification from the server before iOS shows it. Apple only sees its ID.
final class Notice: UNNotificationServiceExtension {
    private var done: ((UNNotificationContent) -> Void)?
    private var content = UNNotificationContent()

    override func didReceive(_ request: UNNotificationRequest, withContentHandler done: @escaping (UNNotificationContent) -> Void) {
        self.done = done
        content = request.content
        guard let picture = NoticePicture.request(content.userInfo) else { return finish() }
        let from = request.identifier
        URLSession.shared.downloadTask(with: picture) { file, response, _ in
            // Apple tells by the ending what a file is.
            let target = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString + ".jpg")
            guard (response as? HTTPURLResponse)?.statusCode == 200, let file, (try? FileManager.default.moveItem(at: file, to: target)) != nil,
                  let attachment = try? UNNotificationAttachment(identifier: from, url: target) else { return self.finish() }
            let new = self.content.mutableCopy() as! UNMutableNotificationContent
            new.attachments = [attachment]
            self.content = new
            self.finish()
        }.resume()
    }

    /// iOS does not want to wait any longer: better without a picture than not at all.
    override func serviceExtensionTimeWillExpire() { finish() }

    private func finish() {
        done?(content)
        done = nil
    }
}
