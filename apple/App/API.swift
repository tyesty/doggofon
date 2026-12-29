import CryptoKit
import Foundation
#if os(iOS)
import DeviceCheck
#endif

struct Camera: Codable, Identifiable, Equatable, Sendable {
    let id, name, kind: String
    let picture, sound: Bool
    let activity, heard, heardName: String
    let otherNames: [String]
    let level, motion: Double
    /// The dog was recognised lately; a voice can be played right now.
    let dog, speaker: Bool
    /// Only of devices that report it.
    let battery: Battery?
    /// Only of cameras that can be turned.
    let steer: Steering?
    /// The camera can give a treat; missing on an older server.
    let treat: Bool?
    /// It delivered in this session and now gives nothing any more; missing on an older server.
    let lost: Bool?

    struct Steering: Codable, Equatable, Sendable {
        let places, follow: Bool
        /// Set while the camera follows people, to try it out without the dog.
        let testUntil: Date?
    }

    struct Battery: Codable, Equatable, Sendable {
        let level: Int
        let charging, low: Bool
    }
}

/// Where a camera can look.
struct Place: Codable, Identifiable, Equatable, Sendable { let id, name: String }

struct Session: Codable, Identifiable, Equatable, Sendable {
    let id: Int64
    let start: Date
    let end: Date?
    /// How many seconds a training is meant to last, 0 for none.
    let target: Int
}

struct LiveState: Codable, Sendable {
    let now: Date
    let cameras: [Camera]
    let session: Session?
    let mood: Mood
    let dog: String
    /// The camera on which something is happening; missing on an older server.
    let focus: String?
    /// The release of the server; missing on an older one.
    let version: String?
    /// The newest release of the apps, empty when unknown; missing on an older server.
    let appVersion: String?
}

/// What the dog is doing over all cameras, worded by the server.
struct Mood: Codable, Equatable, Sendable {
    let kind, tone, text: String
    let since: Date
}

struct ClipSpan: Codable, Equatable, Sendable {
    var before, after: Int
    let max: Int
}

struct Reaction: Codable, Identifiable, Sendable {
    let kind, group, name: String
    let choices: [String]
    var value: String
    var id: String { kind }
}

/// What counts as calm. Names, templates and the numbers to choose from come from the server.
struct CalmRules: Codable, Sendable {
    struct Profile: Codable, Identifiable, Sendable { let id, name, text: String }
    struct Kind: Codable, Identifiable, Sendable {
        let kind, name: String
        var id: String { kind }
    }
    struct Rated: Codable, Identifiable, Sendable {
        let kind, name: String
        /// How it counts with the profile "own".
        var own: Bool
        var id: String { kind }
    }
    var profile: String
    let profiles: [Profile]
    var rated: [Rated]
    var own: [OwnState]
    let templates: [OwnState]
    let kinds: [Kind]
    let maxStates: Int
    let times, minutes: [Int]
}

/// A state that people made themselves. Its id is 0 until it is saved.
struct OwnState: Codable, Identifiable, Hashable, Sendable {
    var id: Int
    var name: String
    var when: [String]
    /// 0: at once, or for so many minutes.
    var times, minutes: Int
    var calm, notify: Bool
}

struct Total: Codable, Hashable, Sendable { let seconds, episodes: Int }

struct Summary: Codable, Hashable, Sendable {
    let seconds, calm, percent, unknown, longestCalm, firstSound: Int
    /// Seconds until the dog came to rest, -1 when it did not or nobody can say; missing on an older server.
    let settled: Int?
    /// The dog clearly never came to rest.
    let restless: Bool?
    let sounds: Total
    let totals: [String: Total]
}

struct SessionRow: Codable, Identifiable, Sendable {
    let id: Int64
    let start: Date
    let end: Date?
    let name: String
    let labels: [String]
    let summary: Summary
    let archived: Bool
}

/// What one version brought, worded by the server.
struct News: Decodable, Identifiable, Sendable {
    let version, date: String
    let items: [String]
    var id: String { version }
    var day: Date? { try? Date(date, strategy: .iso8601.year().month().day()) }
}

struct LabelCount: Codable, Sendable { let name: String; let count: Int }

/// An event in the search results, with the session it belongs to.
struct FoundEvent: Decodable, Identifiable, Sendable {
    let event: DoggofonEvent
    let session: Int64
    let sessionName: String
    var id: Int64 { event.id }
    private enum Keys: String, CodingKey { case session, sessionName }
    init(from decoder: Decoder) throws {
        event = try DoggofonEvent(from: decoder)
        let c = try decoder.container(keyedBy: Keys.self)
        session = try c.decode(Int64.self, forKey: .session)
        sessionName = try c.decode(String.self, forKey: .sessionName)
    }
}

struct Found: Decodable, Sendable {
    let sessions: [SessionRow]
    let events: [FoundEvent]
    let more: Bool
}

struct DoggofonEvent: Codable, Identifiable, Hashable, Sendable {
    let id: Int64
    let camera, kind, name, tone: String
    let gap: Bool
    let start, end: Date
    let peak: Double
    let clip: Bool
    let labels: [String]
    let before: [Cue]
    let suggested: String
    /// The recordings of the cameras that noticed it, the best first, and when each one did; missing on an older server.
    let views: [EventView]?
    let parts: [EventPart]?
    /// Sounds bring their name from the server.
    var title: String { name.isEmpty ? L("kind." + kind) : name }
}

struct EventView: Codable, Identifiable, Hashable, Sendable {
    let id: Int64
    let camera, name: String
    let clip: Bool
}

struct EventPart: Codable, Hashable, Sendable {
    let camera: String
    let start, end: Date
}

/// Something that was noticed shortly before a sound of the dog.
struct Cue: Codable, Hashable, Sendable { let name: String; let seconds: Int }

struct Point: Codable, Identifiable, Sendable {
    let id: Int64
    let start: Date
    let name: String
    let seconds, percent, quiet: Int
    let silent: Bool
    let settled: Int?
    let restless: Bool?
}

struct Week: Codable, Identifiable, Sendable {
    let start: Date
    let sessions, percent, quiet: Int
    let settled: Int?
    var id: Date { start }
}

struct Progress: Codable, Sendable {
    let sessions: [Point]
    let weeks: [Week]
    let sounds, unclear: Int
    let triggers, labels: [LabelCount]
}

struct Trial: Codable, Identifiable, Sendable {
    let id: Int64
    let start: Date
    let target, lasted, first: Int
}

struct Training: Codable, Sendable {
    let goal, next, best: Int
    let reason: String
    let trials: [Trial]
}

struct Voice: Codable, Identifiable, Hashable, Sendable {
    let id: Int64
    let name: String
    let seconds: Double
}

struct Soothe: Codable, Sendable {
    var auto: Bool
    var voice: Int64
    let voices: [Voice]
}

struct Sample: Codable, Sendable {
    let camera: String
    let at: Date
    let level, motion: Double
}

struct SessionDetail: Codable, Sendable {
    let id: Int64
    let start: Date
    let end: Date?
    let name: String
    let summary: Summary
    let cameras: [String: String]
    let events: [DoggofonEvent]
    let samples: [Sample]
    let others: [OtherSound]
    let target: Int
    let details: Details
    /// One sentence about how it went; empty while it runs or when it is unclear.
    let headline: String
    let archived: Bool
}

/// What a recording was made with.
struct Details: Codable, Sendable {
    let cameras: [CameraPart]
    let clips, kept: Int
    let bytes: Int64
    let until: Date?
}

struct CameraPart: Codable, Identifiable, Sendable {
    let id, name, kind: String
    /// Missing on an older server.
    let kindName, icon: String?
    let signal, missing, events: Int
}

/// How often a sound was heard that is not the dog's.
struct OtherSound: Codable, Hashable, Sendable {
    let name: String
    let count: Int
}

/// A code from the server that the string catalog explains, or "offline".
/// Servers before 0.16 do not know accounts, those before 0.19 do not name their sign-in provider.
struct Access: Decodable, Equatable {
    let admin: Bool
    let people: Bool?
    let provider: String?
    let dog: String?
    var hasPeople: Bool { people == true || provider?.isEmpty == false }
}

/// Somebody with an account. `invited` is until when their link works.
struct Person: Decodable, Identifiable {
    let id, name: String
    let admin: Bool
    let passkeys: Int
    let password: Bool
    let invited: Date?
    let isSelf: Bool
    private enum CodingKeys: String, CodingKey { case id, name, admin, passkeys, password, invited, isSelf = "self" }
}

struct DoggofonError: LocalizedError, Equatable {
    let code: String
    var errorDescription: String? { Texts.has("error.\(code)") ? L("error.\(code)") : L("error.internal") }
}

extension JSONDecoder {
    /// Go writes times with up to nine digits after the second.
    static let doggofon: JSONDecoder = {
        let d = JSONDecoder()
        d.dateDecodingStrategy = .custom { decoder in
            let raw = try decoder.singleValueContainer().decode(String.self)
            let plain = raw.replacing(/\.\d+/, with: "")
            guard let date = try? Date(plain, strategy: .iso8601) else {
                throw DecodingError.dataCorrupted(.init(codingPath: decoder.codingPath, debugDescription: raw))
            }
            let fraction = raw.firstMatch(of: /\.\d+/).flatMap { Double("0" + $0.output) } ?? 0
            return date.addingTimeInterval(fraction)
        }
        return d
    }()
}

struct API: Sendable {
    let credentials: Credentials

    private func request(_ path: String, _ method: String = "GET", body: Data? = nil, type: String = "application/json") -> URLRequest {
        var r = URLRequest(url: credentials.server.appending(path: path), timeoutInterval: 15)
        r.httpMethod = method
        r.httpBody = body
        r.setValue("Bearer " + credentials.token, forHTTPHeaderField: "Authorization")
        // The language the app is shown in, which can differ from that of the phone.
        r.setValue(Bundle.main.preferredLocalizations.first ?? "en", forHTTPHeaderField: "Accept-Language")
        if body != nil { r.setValue(type, forHTTPHeaderField: "Content-Type") }
        return r
    }

    @discardableResult
    private func send(_ r: URLRequest) async throws -> Data {
        let data: Data, response: URLResponse
        do { (data, response) = try await URLSession.shared.data(for: r) }
        catch let e as URLError where e.code == .cancelled { throw CancellationError() }
        catch is URLError { throw DoggofonError(code: "offline") }
        try Self.check(response, data)
        return data
    }

    private static func check(_ response: URLResponse, _ data: Data) throws {
        let status = (response as? HTTPURLResponse)?.statusCode ?? 0
        if (200 ..< 300).contains(status) { return }
        let code = (try? JSONDecoder().decode([String: String].self, from: data))?["error"]
        throw DoggofonError(code: code ?? ((502 ... 504).contains(status) ? "offline" : "internal"))
    }

    private func get<T: Decodable>(_ path: String) async throws -> T {
        try JSONDecoder.doggofon.decode(T.self, from: await send(request(path)))
    }

    /// By hand, because URLQueryItem leaves "+" alone, which the server reads as a space.
    private static func encoded(_ s: String) -> String {
        s.addingPercentEncoding(withAllowedCharacters: .init(charactersIn: "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-._~")) ?? ""
    }

    func sessions(archived: Bool) async throws -> [SessionRow] {
        var r = request("api/sessions")
        if archived { r.url = r.url!.appending(queryItems: [URLQueryItem(name: "archived", value: "1")]) }
        return try JSONDecoder.doggofon.decode([SessionRow].self, from: await send(r))
    }
    func archive(_ id: Int64, _ archived: Bool) async throws { try await send(request("api/sessions/\(id)/archive", "PUT", body: JSONEncoder().encode(["archived": archived]))) }
    func session(_ id: Int64) async throws -> SessionDetail { try await get("api/sessions/\(id)") }
    func deleteSession(_ id: Int64) async throws { try await send(request("api/sessions/\(id)", "DELETE")) }

    func nameSession(_ id: Int64, _ name: String) async throws { try await send(request("api/sessions/\(id)", "PUT", body: JSONEncoder().encode(["name": name]))) }

    func state() async throws -> LiveState { try await get("api/state") }
    func news() async throws -> [News] { try await get("api/news") }
    func labels() async throws -> [LabelCount] { try await get("api/labels") }
    /// Replaces the labels of an event and returns them as the server spells them.
    func setLabels(_ event: Int64, _ labels: [String]) async throws -> [String] {
        let data = try await send(request("api/events/\(event)/labels", "PUT", body: JSONEncoder().encode(["labels": labels])))
        return try JSONDecoder().decode([String: [String]].self, from: data)["labels"] ?? []
    }

    func search(_ text: String, label: String?) async throws -> Found {
        var r = request("api/search")
        r.url = URL(string: r.url!.absoluteString + "?q=\(Self.encoded(text))&label=\(Self.encoded(label ?? ""))")
        return try JSONDecoder.doggofon.decode(Found.self, from: await send(r))
    }

    /// A target in seconds makes it a training.
    func setAlone(_ alone: Bool, target: Int = 0) async throws -> Session {
        let body = alone ? try JSONEncoder().encode(["target": target]) : nil
        return try JSONDecoder.doggofon.decode(Session.self, from: await send(request("api/session/" + (alone ? "start" : "stop"), "POST", body: body)))
    }

    func progress() async throws -> Progress { try await get("api/progress") }
    func training() async throws -> Training { try await get("api/training") }
    func setGoal(_ seconds: Int) async throws -> Training {
        try JSONDecoder.doggofon.decode(Training.self, from: await send(request("api/training", "PUT", body: JSONEncoder().encode(["goal": seconds]))))
    }
    func report(_ session: Int64) async throws -> String {
        let out: [String: String] = try await get("api/sessions/\(session)/report")
        return out["text"] ?? ""
    }

    func soothe() async throws -> Soothe { try await get("api/soothe") }
    func setSoothe(auto: Bool, voice: Int64) async throws {
        struct Body: Encodable { let auto: Bool; let voice: Int64 }
        try await send(request("api/soothe", "PUT", body: JSONEncoder().encode(Body(auto: auto, voice: voice))))
    }
    func addVoice(name: String, file: URL) async throws {
        var r = request("api/voices", "POST", body: try Data(contentsOf: file), type: "audio/mp4")
        r.url = URL(string: r.url!.absoluteString + "?name=" + Self.encoded(name))
        r.timeoutInterval = 60
        try await send(r)
    }
    func deleteVoice(_ id: Int64) async throws { try await send(request("api/voices/\(id)", "DELETE")) }
    func voice(_ id: Int64) async throws -> Data { try await send(request("api/voices/\(id)")) }
    func play(_ voice: Int64, camera: String) async throws {
        try await send(request("api/cameras/\(camera)/play", "POST", body: JSONEncoder().encode(["voice": voice])))
    }

    /// Tells how full this device is while it films.
    func report(battery: Int, charging: Bool, camera: String) async throws {
        struct Body: Encodable { let level: Int; let charging: Bool }
        try await send(request("api/cameras/\(camera)/battery", "PUT", body: JSONEncoder().encode(Body(level: battery, charging: charging))))
    }

    /// Turns for a little more than a second; repeat it to go on.
    func move(_ camera: String, pan: Double, tilt: Double) async throws {
        try await send(request("api/cameras/\(camera)/move", "POST", body: JSONEncoder().encode(["pan": pan, "tilt": tilt])))
    }
    func treat(_ camera: String) async throws { try await send(request("api/cameras/\(camera)/treat", "POST")) }
    func stop(_ camera: String) async throws { try await send(request("api/cameras/\(camera)/stop", "POST")) }
    func places(_ camera: String) async throws -> [Place] { try await get("api/cameras/\(camera)/places") }
    func savePlace(_ camera: String, name: String) async throws { try await send(request("api/cameras/\(camera)/places", "POST", body: JSONEncoder().encode(["name": name]))) }
    func removePlace(_ camera: String, _ p: Place) async throws { try await send(place(camera, p, "", "DELETE")) }
    func go(_ camera: String, to p: Place) async throws { try await send(place(camera, p, "/go", "POST")) }
    /// The camera chose the id, so it may hold anything.
    private func place(_ camera: String, _ p: Place, _ rest: String, _ method: String) -> URLRequest {
        var r = request("api/cameras/\(camera)/places", method)
        r.url = URL(string: r.url!.absoluteString + "/" + Self.encoded(p.id) + rest)
        return r
    }
    func setTest(_ camera: String, _ on: Bool) async throws { try await send(request("api/cameras/\(camera)/test", "PUT", body: JSONEncoder().encode(["on": on]))) }
    func setFollow(_ camera: String, _ on: Bool) async throws { try await send(request("api/cameras/\(camera)/follow", "PUT", body: JSONEncoder().encode(["on": on]))) }

    /// The recordings this device has to play as a camera, until the connection breaks.
    func calls(camera: String) -> AsyncThrowingStream<Int64, Error> {
        AsyncThrowingStream { out in
            let task = Task {
                do {
                    var r = request("api/cameras/\(camera)/calls")
                    r.timeoutInterval = 45 // Doggofon says every 20 seconds that it is still there
                    let (bytes, response) = try await URLSession.shared.bytes(for: r)
                    try Self.check(response, Data())
                    for try await line in bytes.lines where line.hasPrefix("data: ") {
                        if let id = try JSONDecoder().decode([String: Int64].self, from: Data(line.dropFirst(6).utf8))["voice"] { out.yield(id) }
                    }
                    out.finish()
                } catch { out.finish(throwing: error) }
            }
            out.onTermination = { _ in task.cancel() }
        }
    }

    /// Adds this device as a camera and returns its id.
    func addCamera(name: String) async throws -> String {
        struct Out: Decodable { let id: String }
        let body = try JSONEncoder().encode(["name": name, "kind": "browser"])
        return try JSONDecoder().decode(Out.self, from: await send(request("api/cameras", "POST", body: body))).id
    }

    func rename(_ camera: String, _ name: String) async throws { try await send(request("api/cameras/\(camera)", "PUT", body: JSONEncoder().encode(["name": name]))) }

    /// Exchanges the WebRTC descriptions for watching or sending a camera.
    struct ICEServer: Decodable { let urls: [String]; let username, credential: String? }

    /// From another network both ends need help to find each other; the server knows who gives it.
    func ice(camera: String) async throws -> [ICEServer] {
        struct Answer: Decodable { let iceServers: [ICEServer] }
        let a: Answer = try await get("api/cameras/\(camera)/ice")
        return a.iceServers
    }

    func offer(camera: String, publish: Bool, sdp: String) async throws -> String {
        let r = request("api/cameras/\(camera)/" + (publish ? "publish" : "watch"), "POST", body: Data(sdp.utf8), type: "application/sdp")
        return String(decoding: try await send(r), as: UTF8.self)
    }

    func clipSpan() async throws -> ClipSpan { try await get("api/clip-span") }
    func setClipSpan(_ span: ClipSpan) async throws {
        try await send(request("api/clip-span", "PUT", body: JSONEncoder().encode(["before": span.before, "after": span.after])))
    }

    func calmRules() async throws -> CalmRules { try await get("api/states") }
    /// Replaces everything and returns what counts now.
    func setCalmRules(_ r: CalmRules) async throws -> CalmRules {
        struct Body: Encodable { let profile: String; let calm: [String: Bool]; let own: [OwnState] }
        let body = Body(profile: r.profile, calm: Dictionary(uniqueKeysWithValues: r.rated.map { ($0.kind, $0.own) }), own: r.own)
        return try JSONDecoder.doggofon.decode(CalmRules.self, from: await send(request("api/states", "PUT", body: JSONEncoder().encode(body))))
    }

    /// What this person may do here, and how people sign in.
    func access() async throws -> Access { try await get("api/setup") }

    func setDog(_ name: String) async throws { try await send(request("api/settings", "PUT", body: JSONEncoder().encode(["dog": name]))) }

    func people() async throws -> [Person] { try await get("api/people") }
    private struct Invitation: Decodable { let link: URL }
    private func link(_ r: URLRequest) async throws -> URL { try JSONDecoder.doggofon.decode(Invitation.self, from: await send(r)).link }
    /// Adds somebody and returns the link that is their way in.
    func invite(_ name: String, admin: Bool) async throws -> URL {
        struct New: Encodable { let name: String; let admin: Bool }
        return try await link(request("api/people", "POST", body: JSONEncoder().encode(New(name: name, admin: admin))))
    }
    func newLink(for id: String) async throws -> URL { try await link(request("api/people/\(id)/link", "POST")) }
    func setAdmin(_ on: Bool, for id: String) async throws { try await send(request("api/people/\(id)", "PUT", body: JSONEncoder().encode(["admin": on]))) }
    func remove(person id: String) async throws { try await send(request("api/people/\(id)", "DELETE")) }

    #if os(iOS)
    /// Introduces the server to the relay for notifications if nobody has done that yet. Only admins may,
    /// and the server says when it is needed. The relay wants Apple's word that the genuine app does this,
    /// which only an iPhone or iPad can get.
    func introduceToRelay() async throws {
        struct Setup: Decodable { let admin: Bool; let pushMissing: Bool? }
        let relay = Bundle.main.object(forInfoDictionaryKey: "DoggofonRelay") as? String ?? ""
        let service = DCAppAttestService.shared
        guard let start = URL(string: "https://\(relay)/challenge"), !relay.isEmpty, service.isSupported else { return }
        let setup: Setup = try await get("api/setup")
        guard setup.admin, setup.pushMissing == true else { return }
        struct Question: Decodable { let challenge: String }
        var ask = URLRequest(url: start)
        ask.httpMethod = "POST"
        guard let (raw, _) = try? await URLSession.shared.data(for: ask), let challenge = try? JSONDecoder().decode(Question.self, from: raw).challenge
        else { throw DoggofonError(code: "push_unreachable") }
        // Apple wants the same key again if its service was away.
        let kept = "attestKey"
        let key: String, statement: Data
        do {
            key = if let old = UserDefaults.standard.string(forKey: kept) { old } else { try await service.generateKey() }
            UserDefaults.standard.set(key, forKey: kept)
            statement = try await service.attestKey(key, clientDataHash: Data(SHA256.hash(data: Data(challenge.utf8))))
        } catch {
            if (error as? DCError)?.code == .serverUnavailable { throw DoggofonError(code: "push_unreachable") }
            UserDefaults.standard.removeObject(forKey: kept)
            throw DoggofonError(code: "push_proof")
        }
        UserDefaults.standard.removeObject(forKey: kept)
        let proof = ["relay": relay, "challenge": challenge, "key": key, "statement": statement.base64EncodedString()]
        try await send(request("api/push/join", "POST", body: JSONEncoder().encode(proof)))
    }
    #endif
    func reactions() async throws -> [Reaction] { try await get("api/reactions") }
    func setReaction(_ kind: String, _ value: String) async throws {
        try await send(request("api/reactions/\(kind)", "PUT", body: JSONEncoder().encode(["value": value])))
    }

    /// kind is empty for notifications, "activity" for starting a Live Activity and "activity:<session>" for a running one.
    func registerPush(token: String, kind: String = "") async throws {
        #if DEBUG
        let sandbox = true
        #else
        let sandbox = false
        #endif
        struct Body: Encodable { let token: String; let sandbox: Bool; let kind: String }
        try await send(request("api/device", "PUT", body: JSONEncoder().encode(Body(token: token, sandbox: sandbox, kind: kind))))
    }

    /// Signing out also ends the notifications of this device.
    func signOut() async throws { try await send(request("auth/logout", "POST")) }

    /// Loads a clip into a temporary file, because the player cannot send the token.
    /// What a camera sees now, small.
    func picture(camera: String) async throws -> Data { try await send(request("api/cameras/\(camera)/picture")) }
    func still(session: Int64, event: Int64) async throws -> Data { try await send(request("api/sessions/\(session)/clips/\(event)/still")) }

    func clip(session: Int64, event: Int64) async throws -> URL {
        let file = FileManager.default.temporaryDirectory.appending(path: "doggofon-\(session)-\(event).mp4")
        if FileManager.default.fileExists(atPath: file.path) { return file }
        try await send(request("api/sessions/\(session)/clips/\(event)")).write(to: file, options: [.atomic, .completeFileProtection])
        return file
    }

    /// The live state, once a second, until the connection breaks.
    func live() -> AsyncThrowingStream<LiveState, Error> {
        AsyncThrowingStream { out in
            let task = Task {
                do {
                    var r = request("api/live")
                    // Doggofon sends every second, so a silent connection is a dead one.
                    r.timeoutInterval = 6
                    let (bytes, response) = try await URLSession.shared.bytes(for: r)
                    if (response as? HTTPURLResponse)?.statusCode == 401 { throw DoggofonError(code: "login_required") }
                    try Self.check(response, Data())
                    for try await line in bytes.lines where line.hasPrefix("data: ") {
                        out.yield(try JSONDecoder.doggofon.decode(LiveState.self, from: Data(line.dropFirst(6).utf8)))
                    }
                    out.finish()
                } catch { out.finish(throwing: error) }
            }
            out.onTermination = { _ in task.cancel() }
        }
    }

    // MARK: sign-in

    static func signInURL(server: URL, verifier: String, device: String) -> URL {
        server.appending(path: "auth/login").appending(queryItems: [
            .init(name: "app", value: "1"), .init(name: "challenge", value: PKCE.challenge(verifier)), .init(name: "device", value: String(device.prefix(20))),
        ])
    }

    static func token(server: URL, code: String, verifier: String) async throws -> Credentials {
        struct Out: Decodable { let token: String }
        var r = URLRequest(url: server.appending(path: "auth/app/token"))
        r.httpMethod = "POST"
        r.httpBody = try JSONEncoder().encode(["code": code, "verifier": verifier])
        let (data, response) = try await URLSession.shared.data(for: r)
        try check(response, data)
        return Credentials(server: server, token: try JSONDecoder().decode(Out.self, from: data).token)
    }
}
