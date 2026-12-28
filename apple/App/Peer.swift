import AVFoundation
import SwiftUI
@preconcurrency import WebRTC

/// One WebRTC connection to Doggofon, either watching a camera or being one.
@MainActor
final class Peer: NSObject {
    enum Status { case connecting, live, lost }

    #if os(iOS)
    static let viewing = RTCPeerConnectionFactory(encoderFactory: RTCDefaultVideoEncoderFactory(), decoderFactory: RTCDefaultVideoDecoderFactory(), audioDevice: Speaker())
    static let filming = RTCPeerConnectionFactory(encoderFactory: RTCDefaultVideoEncoderFactory(), decoderFactory: RTCDefaultVideoDecoderFactory(), audioDevice: RawMicrophone())
    #else
    /// On the Mac, WebRTC takes the microphone as it is by itself: the one chosen in the system settings.
    static let filming = RTCPeerConnectionFactory(encoderFactory: RTCDefaultVideoEncoderFactory(), decoderFactory: RTCDefaultVideoDecoderFactory())
    #endif

    private let pc: RTCPeerConnection
    private let config = RTCConfiguration()
    private var gathered: CheckedContinuation<Void, Never>?
    var onStatus: (Status) -> Void = { _ in }
    private(set) var remoteVideo: RTCVideoTrack?
    private var remoteAudio: RTCAudioTrack?

    init(_ factory: RTCPeerConnectionFactory) {
        config.sdpSemantics = .unifiedPlan
        config.iceServers = []
        pc = factory.peerConnection(with: config, constraints: RTCMediaConstraints(mandatoryConstraints: nil, optionalConstraints: nil), delegate: nil)!
        super.init()
        pc.delegate = self
    }

    func watch(_ camera: String, api: API) async throws {
        let recv = RTCRtpTransceiverInit()
        recv.direction = .recvOnly
        let video = pc.addTransceiver(of: .video, init: recv), audio = pc.addTransceiver(of: .audio, init: recv)
        remoteVideo = video?.receiver.track as? RTCVideoTrack
        remoteAudio = audio?.receiver.track as? RTCAudioTrack
        remoteAudio?.isEnabled = false
        try await negotiate(camera, publish: false, api: api)
    }

    var muted: Bool {
        get { remoteAudio?.isEnabled != true }
        set { remoteAudio?.isEnabled = !newValue }
    }

    func publish(_ camera: String, video: RTCVideoTrack, audio: RTCAudioTrack, api: API) async throws {
        let send = RTCRtpTransceiverInit()
        send.direction = .sendOnly
        send.streamIds = ["doggofon"]
        let v = pc.addTransceiver(with: video, init: send)
        _ = pc.addTransceiver(with: audio, init: send)
        // H.264 plays everywhere and Doggofon can store it as it is.
        let all = Self.filming.rtpSenderCapabilities(forKind: "video").codecs
        let h264 = all.filter { $0.name == "H264" }
        if !h264.isEmpty { try v?.setCodecPreferences(h264 + all.filter { $0.name == "rtx" }, error: ()) }
        // By itself, WebRTC begins with very little and shrinks the picture for a long time, too small
        // to recognize the dog. On a weak connection rather fewer pictures than smaller ones.
        if let sender = v?.sender {
            let p = sender.parameters
            p.degradationPreference = NSNumber(value: RTCDegradationPreference.maintainResolution.rawValue)
            sender.parameters = p
        }
        let bits = Resolution.chosen.bits
        _ = pc.setBweMinBitrateBps(100_000, currentBitrateBps: NSNumber(value: bits.start), maxBitrateBps: NSNumber(value: bits.most))
        try await negotiate(camera, publish: true, api: api)
    }

    private func negotiate(_ camera: String, publish: Bool, api: API) async throws {
        let none = RTCMediaConstraints(mandatoryConstraints: nil, optionalConstraints: nil)
        // Without help the direct way at home still works.
        if let list = try? await api.ice(camera: camera), !list.isEmpty {
            config.iceServers = list.map { RTCIceServer(urlStrings: $0.urls, username: $0.username, credential: $0.credential) }
            pc.setConfiguration(config)
        }
        try await pc.setLocalDescription(try await pc.offer(for: none))
        // All addresses go into one offer.
        if pc.iceGatheringState != .complete {
            await withCheckedContinuation { c in
                gathered = c
                Task { try? await Task.sleep(for: .seconds(2.5)); self.finishGathering() }
            }
        }
        guard let sdp = pc.localDescription?.sdp else { throw DoggofonError(code: "no_stream") }
        var answer = try await api.offer(camera: camera, publish: publish, sdp: sdp)
        // The answer names H.264 level 3.1, which ends at 720p: above it, WebRTC would send nothing.
        // Doggofon passes the picture on as it is, so level 4 is fine.
        if publish { answer = answer.replacing("profile-level-id=42e01f", with: "profile-level-id=42e028") }
        try await pc.setRemoteDescription(RTCSessionDescription(type: .answer, sdp: answer))
    }

    private func finishGathering() { gathered?.resume(); gathered = nil }

    func close() {
        onStatus = { _ in }
        finishGathering()
        pc.close()
    }

    #if os(iOS)
    /// Prepares the sound for watching (plays only) or filming (records).
    static func audio(recording: Bool) {
        let c = RTCAudioSessionConfiguration.webRTC()
        c.category = recording ? AVAudioSession.Category.playAndRecord.rawValue : AVAudioSession.Category.playback.rawValue
        c.categoryOptions = recording ? [.defaultToSpeaker, .mixWithOthers] : .mixWithOthers
        c.mode = AVAudioSession.Mode.default.rawValue
        RTCAudioSessionConfiguration.setWebRTC(c)
        let s = RTCAudioSession.sharedInstance()
        s.lockForConfiguration()
        try? s.setConfiguration(c)
        s.unlockForConfiguration()
    }
    #endif
}

extension Peer: RTCPeerConnectionDelegate {
    nonisolated func peerConnection(_ pc: RTCPeerConnection, didChange state: RTCPeerConnectionState) {
        Task { @MainActor in
            switch state {
            case .connected: onStatus(.live)
            case .failed, .disconnected, .closed: onStatus(.lost)
            default: break
            }
        }
    }
    nonisolated func peerConnection(_ pc: RTCPeerConnection, didChange state: RTCIceGatheringState) {
        if state == .complete { Task { @MainActor in finishGathering() } }
    }
    nonisolated func peerConnection(_ pc: RTCPeerConnection, didChange state: RTCSignalingState) {}
    nonisolated func peerConnection(_ pc: RTCPeerConnection, didAdd stream: RTCMediaStream) {}
    nonisolated func peerConnection(_ pc: RTCPeerConnection, didRemove stream: RTCMediaStream) {}
    nonisolated func peerConnectionShouldNegotiate(_ pc: RTCPeerConnection) {}
    nonisolated func peerConnection(_ pc: RTCPeerConnection, didChange state: RTCIceConnectionState) {}
    nonisolated func peerConnection(_ pc: RTCPeerConnection, didGenerate candidate: RTCIceCandidate) {}
    nonisolated func peerConnection(_ pc: RTCPeerConnection, didRemove candidates: [RTCIceCandidate]) {}
    nonisolated func peerConnection(_ pc: RTCPeerConnection, didOpen channel: RTCDataChannel) {}
}

#if os(iOS)
/// Shows a video track.
struct VideoView: UIViewRepresentable {
    let track: RTCVideoTrack?
    var fill = false
    var onSize: (@MainActor @Sendable (CGSize) -> Void)?

    func makeUIView(context: Context) -> RTCMTLVideoView {
        let v = RTCMTLVideoView()
        v.delegate = context.coordinator
        v.videoContentMode = fill ? .scaleAspectFill : .scaleAspectFit
        return v
    }
    func updateUIView(_ v: RTCMTLVideoView, context: Context) {
        context.coordinator.onSize = onSize
        if context.coordinator.track === track { return }
        context.coordinator.track?.remove(v)
        track?.add(v)
        context.coordinator.track = track
    }
    static func dismantleUIView(_ v: RTCMTLVideoView, coordinator: Coordinator) { coordinator.track?.remove(v) }
    func makeCoordinator() -> Coordinator { Coordinator() }
    final class Coordinator: NSObject, RTCVideoViewDelegate {
        var track: RTCVideoTrack?
        var onSize: (@MainActor @Sendable (CGSize) -> Void)?
        func videoView(_ videoView: any RTCVideoRenderer, didChangeVideoSize size: CGSize) {
            guard size.width > 0, size.height > 0, let onSize else { return }
            Task { @MainActor in onSize(size) }
        }
    }
}
#endif
