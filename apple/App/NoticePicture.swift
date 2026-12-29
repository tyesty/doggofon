import Foundation

/// Where the picture of a notification is.
enum NoticePicture {
    static func request(_ info: [AnyHashable: Any]) -> URLRequest? {
        guard let id = info["picture"] as? String, id.wholeMatch(of: /[A-Z2-7]{1,64}/) != nil, let c = Keychain.load() else { return nil }
        var r = URLRequest(url: c.server.appending(path: "api/notices/\(id)/picture"), timeoutInterval: 15)
        r.setValue("Bearer " + c.token, forHTTPHeaderField: "Authorization")
        return r
    }
}
