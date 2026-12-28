import AVFoundation
import Foundation
import Observation
@preconcurrency import WebRTC

/// How large the picture of this device is at least.
enum Resolution: Int, CaseIterable, Identifiable {
    case small = 540, normal = 720, large = 1080

    var id: Int { rawValue }
    var width: Int { rawValue * 16 / 9 }
    /// Bits a second to begin with and at most.
    var bits: (start: Int, most: Int) {
        switch self {
        case .small: (1_200_000, 2_000_000)
        case .normal: (2_000_000, 3_000_000)
        case .large: (3_500_000, 6_000_000)
        }
    }
    static var chosen: Resolution { Resolution(rawValue: UserDefaults.standard.integer(forKey: "resolution")) ?? .normal }
}

/// Turns this device into a camera, or a Mac into several. Lives outside the views, so filming goes
/// on whatever is on screen.
@MainActor @Observable
final class Filming {
    static let shared = Filming()

    /// A camera to film with: its id in the system (empty on iPhone and iPad) and its name in Doggofon.
    struct Wanted { let device, name: String }

    private(set) var on = false
    private(set) var shots: [Shot] = []
    var problem: String?
    var denied = false
    var fine: Bool { shots.allSatisfy(\.fine) }
    /// What the device is doing, in words; with several cameras, the first that has a problem.
    var text: String {
        guard let shot = shots.first(where: { !$0.fine }) ?? shots.first else { return "" }
        return shots.count > 1 && !shot.fine ? "\(shot.name): \(shot.text)" : shot.text
    }

    @ObservationIgnored private var calls: Task<Void, Never>?
    @ObservationIgnored private var battery: Task<Void, Never>?
    @ObservationIgnored private var player: AVAudioPlayer?
    @ObservationIgnored private var observers: [NSObjectProtocol] = []

    func start(_ wanted: [Wanted]) async {
        guard let api = Model.shared.api, !on, !wanted.isEmpty else { return }
        problem = nil
        denied = false
        let video = await AVCaptureDevice.requestAccess(for: .video), sound = await AVCaptureDevice.requestAccess(for: .audio)
        guard video, sound else { return denied = true }
        guard let known = Model.shared.state?.cameras else { return problem = L("error.offline") }
        do {
            for w in wanted {
                if let old = known.first(where: { $0.id == Shot.id(of: w.device) }) {
                    if old.name != w.name { try await api.rename(old.id, w.name) }
                } else { Shot.keep(try await api.addCamera(name: w.name), for: w.device) }
            }
        } catch { return problem = error.localizedDescription }

        on = true
        Device.stayAwake(true)
        #if os(iOS)
        Peer.audio(recording: true)
        #endif
        // Filters for speech would remove barking.
        let raw = ["googEchoCancellation", "googNoiseSuppression", "googAutoGainControl", "googHighpassFilter"]
        let constraints = RTCMediaConstraints(mandatoryConstraints: Dictionary(uniqueKeysWithValues: raw.map { ($0, "false") }), optionalConstraints: nil)
        // All cameras send the same sound. Doggofon counts what several of them hear once.
        let audio = Peer.filming.audioTrack(with: Peer.filming.audioSource(with: constraints), trackId: "audio")
        shots = wanted.compactMap { w in Shot.id(of: w.device).map { Shot(id: $0, device: w.device, name: w.name, audio: audio) } }
        watchInterruptions()
        for shot in shots {
            await shot.capture()
            guard on else { return shot.stop() }
            shot.connect(api)
        }
        calls = Task { await listen(api) }
        battery = Task { await reportBattery(api) }
    }

    func stop() {
        calls?.cancel()
        calls = nil
        battery?.cancel()
        battery = nil
        player?.stop()
        player = nil
        shots.forEach { $0.stop() }
        shots = []
        observers.forEach(NotificationCenter.default.removeObserver)
        observers = []
        on = false
        Device.stayAwake(false)
    }

    /// Somebody removed this camera from Doggofon; the next start adds it again.
    fileprivate func lost(_ shot: Shot, _ why: DoggofonError) {
        problem = why.code == "not_found" ? L("film.removed", shot.name) : why.localizedDescription
        Shot.keep(nil, for: shot.device)
        shot.stop()
        shots.removeAll { $0 === shot }
        if shots.isEmpty { stop() }
    }

    /// Once a minute, and right away when somebody plugs the device in or out.
    private func reportBattery(_ api: API) async {
        var sent: (charging: Bool, at: ContinuousClock.Instant)?
        while !Task.isCancelled {
            #if os(macOS)
            shots.forEach { $0.look() }
            #endif
            if let b = Device.battery, sent?.charging != b.charging || sent!.at.duration(to: .now) >= .seconds(60) {
                sent = (b.charging, .now)
                for shot in shots { try? await api.report(battery: b.level, charging: b.charging, camera: shot.id) }
            }
            try? await Task.sleep(for: .seconds(3))
        }
    }

    /// Plays the recordings somebody sends to the dog. Only the first camera answers for the one
    /// speaker of this device, or everything would sound several times.
    private func listen(_ api: API) async {
        while !Task.isCancelled {
            guard let id = shots.first?.id else { return }
            do {
                for try await voice in api.calls(camera: id) {
                    // A recording that does not load must not end the connection.
                    guard let data = try? await api.voice(voice), !Task.isCancelled else { continue }
                    player = try? AVAudioPlayer(data: data, fileTypeHint: AVFileType.m4a.rawValue)
                    player?.play()
                }
            } catch {}
            try? await Task.sleep(for: .seconds(2))
        }
    }

    private func watchInterruptions() {
        let c = NotificationCenter.default
        #if os(iOS)
        // iOS pauses the camera in the background or during a call. The sound goes on where iOS allows it.
        observers = [(AVCaptureSession.wasInterruptedNotification, true), (AVCaptureSession.interruptionEndedNotification, false)].map { name, paused in
            c.addObserver(forName: name, object: nil, queue: .main) { _ in MainActor.assumeIsolated { Filming.shared.shots.forEach { $0.paused = paused } } }
        }
        #else
        // Somebody plugs a camera in or out. The others must not notice.
        observers = [AVCaptureDevice.wasConnectedNotification, AVCaptureDevice.wasDisconnectedNotification].map {
            c.addObserver(forName: $0, object: nil, queue: .main) { n in
                guard let id = (n.object as? AVCaptureDevice)?.uniqueID else { return }
                Task { @MainActor in for shot in Filming.shared.shots where shot.device == id { await shot.capture() } }
            }
        }
        #endif
    }
}

/// One camera that films for Doggofon.
@MainActor @Observable
final class Shot: Identifiable {
    enum Status { case connecting, live, retry }

    /// The camera in Doggofon and the one in the system.
    let id, device: String
    private let first: String
    /// Somebody may rename it in Doggofon meanwhile.
    var name: String { Shot.known(device) ?? first }
    let track: RTCVideoTrack
    private(set) var status = Status.connecting
    fileprivate(set) var paused = false
    /// The lid is closed: the camera runs and sees nothing.
    private(set) var covered = false
    private(set) var front = false

    var fine: Bool { status == .live && !paused && !covered }
    var text: String {
        switch status {
        case .connecting: L("film.connecting")
        case .retry: L("film.retry")
        case .live: L(paused || covered ? "film.noPicture" : "film.live")
        }
    }

    @ObservationIgnored private let audio: RTCAudioTrack
    @ObservationIgnored private let capturer: RTCCameraVideoCapturer
    @ObservationIgnored private var peer: Peer?
    @ObservationIgnored private var loop: Task<Void, Never>?

    /// What a camera is in Doggofon; kept, so it does not add itself again every time.
    static func id(of device: String) -> String? { UserDefaults.standard.string(forKey: key(device)) }
    static func keep(_ id: String?, for device: String) { UserDefaults.standard.set(id, forKey: key(device)) }
    private static func key(_ device: String) -> String { device.isEmpty ? "camera" : "camera." + device }

    /// The name of a camera of this device in Doggofon, if it is there.
    static func known(_ device: String) -> String? { id(of: device).flatMap { id in Model.shared.state?.cameras.first { $0.id == id }?.name } }

    fileprivate init(id: String, device: String, name: String, audio: RTCAudioTrack) {
        self.id = id
        self.device = device
        first = name
        self.audio = audio
        let source = Peer.filming.videoSource()
        track = Peer.filming.videoTrack(with: source, trackId: "video")
        capturer = RTCCameraVideoCapturer(delegate: source)
    }

    fileprivate func connect(_ api: API) { loop = Task { await run(api) } }

    fileprivate func stop() {
        loop?.cancel()
        loop = nil
        peer?.close()
        peer = nil
        capturer.stopCapture()
    }

    #if os(iOS)
    func flip() async {
        front.toggle()
        await capture()
    }
    #else
    fileprivate func look() { covered = camera?.isSuspended == true }
    #endif

    private var camera: AVCaptureDevice? {
        #if os(iOS)
        let devices = RTCCameraVideoCapturer.captureDevices()
        return devices.first { $0.position == (front ? .front : .back) } ?? devices.first
        #else
        // Another one than chosen would film something else, so rather none.
        return Device.cameras.first { $0.uniqueID == device }
        #endif
    }

    fileprivate func capture() async {
        paused = true // until the camera really runs
        guard let camera else { return await capturer.stopCapture() }
        let least = Resolution.chosen, all = RTCCameraVideoCapturer.supportedFormats(for: camera)
        let slow = all.filter { f in f.videoSupportedFrameRateRanges.contains { $0.minFrameRate <= 15 && $0.maxFrameRate >= 15 } }
        // Some USB cameras know only their own speed.
        guard let format = (slow.isEmpty ? all : slow).min(by: { size($0, least) < size($1, least) }) else { return }
        let fps = slow.isEmpty ? Int((format.videoSupportedFrameRateRanges.map(\.maxFrameRate).min() ?? 30).rounded()) : 15
        paused = (try? await capturer.startCapture(with: camera, format: format, fps: fps)) == nil
    }

    /// The smallest picture that is large enough comes first; the largest one if none is.
    private func size(_ f: AVCaptureDevice.Format, _ least: Resolution) -> Int {
        let d = CMVideoFormatDescriptionGetDimensions(f.formatDescription), all = Int(d.width) * Int(d.height)
        return Int(d.width) >= least.width && Int(d.height) >= least.rawValue ? all : 1 << 40 - all
    }

    /// Keeps the connection up until filming ends.
    private func run(_ api: API) async {
        while !Task.isCancelled {
            let p = Peer(Peer.filming)
            peer = p
            let (events, feed) = AsyncStream.makeStream(of: Peer.Status.self)
            p.onStatus = { feed.yield($0) }
            do {
                try await p.publish(id, video: track, audio: audio, api: api)
                for await s in events {
                    if s == .live { status = .live }
                    if s == .lost { break }
                }
            } catch let e as DoggofonError where e.code == "not_found" {
                if !Task.isCancelled { Filming.shared.lost(self, e) }
                return
            } catch let e as DoggofonError where e.code == "login_required" {
                if !Task.isCancelled { Filming.shared.stop() }
                return
            } catch {}
            p.close()
            if Task.isCancelled { return }
            status = .retry
            try? await Task.sleep(for: .seconds(2))
        }
    }
}
