import AVFoundation
@preconcurrency import WebRTC

/// The sound of a camera, for WebRTC. The built-in audio of WebRTC is made for calls and always
/// opens the microphone too. iOS refuses that while the app only watches, and then nothing is
/// heard at all. This one only plays.
final class Speaker: NSObject, RTCAudioDevice, @unchecked Sendable {
    private let lock = NSRecursiveLock()
    private var delegate: RTCAudioDeviceDelegate?
    private var engine: AVAudioEngine?
    private var observers: [NSObjectProtocol] = []
    private static let rate = 48_000.0

    let deviceInputSampleRate = Speaker.rate
    let inputIOBufferDuration = 0.02
    let inputNumberOfChannels = 1
    let inputLatency = 0.0
    let deviceOutputSampleRate = Speaker.rate
    let outputIOBufferDuration = 0.02
    let outputNumberOfChannels = 1
    let outputLatency = 0.0

    var isInitialized: Bool { lock.withLock { delegate != nil } }
    private(set) var isPlayoutInitialized = false
    private(set) var isPlaying = false
    let isRecordingInitialized = false
    let isRecording = false

    func initialize(with delegate: RTCAudioDeviceDelegate) -> Bool {
        lock.withLock { self.delegate = delegate }
        return true
    }

    func terminateDevice() -> Bool {
        _ = stopPlayout()
        lock.withLock { delegate = nil }
        return true
    }

    func initializeRecording() -> Bool { false }
    func startRecording() -> Bool { false }
    func stopRecording() -> Bool { true }
    func initializePlayout() -> Bool { isPlayoutInitialized = true; return true }

    func startPlayout() -> Bool {
        lock.withLock {
            guard !isPlaying else { return true }
            isPlaying = true
            let c = NotificationCenter.default
            // Headphones, another app or a call change or stop the output; then it has to start anew.
            observers = [
                c.addObserver(forName: .AVAudioEngineConfigurationChange, object: nil, queue: nil) { [weak self] n in
                    guard let self, lock.withLock({ n.object as? AVAudioEngine === self.engine }) else { return }
                    restart(after: 0.3)
                },
                c.addObserver(forName: AVAudioSession.interruptionNotification, object: nil, queue: nil) { [weak self] n in
                    if n.userInfo?[AVAudioSessionInterruptionTypeKey] as? UInt == AVAudioSession.InterruptionType.ended.rawValue { self?.restart(after: 0.3) }
                },
                c.addObserver(forName: AVAudioSession.mediaServicesWereResetNotification, object: nil, queue: nil) { [weak self] _ in self?.restart(after: 0.3) },
            ]
            run()
            return true
        }
    }

    func stopPlayout() -> Bool {
        lock.withLock {
            isPlaying = false
            isPlayoutInitialized = false
            observers.forEach(NotificationCenter.default.removeObserver)
            observers = []
            halt()
        }
        return true
    }

    /// Later and not at once: inside a notification the engine is still busy with its change, and
    /// during a call the output is taken.
    private func restart(after seconds: Double) {
        DispatchQueue.global().asyncAfter(deadline: .now() + seconds) { [self] in
            lock.withLock {
                guard isPlaying else { return }
                halt()
                run()
            }
        }
    }

    private func halt() {
        engine?.stop()
        engine = nil
    }

    private func run() {
        guard let delegate, let format = AVAudioFormat(commonFormat: .pcmFormatInt16, sampleRate: Self.rate, channels: 1, interleaved: true) else { return }
        try? AVAudioSession.sharedInstance().setActive(true)
        let e = AVAudioEngine()
        let fetch = delegate.getPlayoutData
        let source = AVAudioSourceNode(format: format) { silent, time, frames, out in
            var flags = AudioUnitRenderActionFlags()
            let status = fetch(&flags, time, 0, frames, out)
            silent.pointee = ObjCBool(status != noErr)
            return noErr
        }
        e.attach(source)
        e.connect(source, to: e.mainMixerNode, format: AVAudioFormat(standardFormatWithSampleRate: Self.rate, channels: 1))
        do {
            try e.start()
            engine = e
        } catch { restart(after: 3) }
    }
}
