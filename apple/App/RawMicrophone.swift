import AVFoundation
@preconcurrency import WebRTC

/// The microphone as it is, for WebRTC. The built-in audio of WebRTC always uses Apple's voice
/// processing, which is made for calls and would remove barking. It only records and plays nothing.
final class RawMicrophone: NSObject, RTCAudioDevice, @unchecked Sendable {
    private let lock = NSRecursiveLock()
    private var delegate: RTCAudioDeviceDelegate?
    private var engine: AVAudioEngine?
    private var observers: [NSObjectProtocol] = []
    private static let rate = 48_000.0

    let deviceInputSampleRate = RawMicrophone.rate
    let inputIOBufferDuration = 0.02
    let inputNumberOfChannels = 1
    let inputLatency = 0.0
    let deviceOutputSampleRate = RawMicrophone.rate
    let outputIOBufferDuration = 0.02
    let outputNumberOfChannels = 1
    let outputLatency = 0.0

    var isInitialized: Bool { lock.withLock { delegate != nil } }
    private(set) var isPlayoutInitialized = false
    private(set) var isPlaying = false
    private(set) var isRecordingInitialized = false
    private(set) var isRecording = false

    func initialize(with delegate: RTCAudioDeviceDelegate) -> Bool {
        lock.withLock { self.delegate = delegate }
        return true
    }

    func terminateDevice() -> Bool {
        _ = stopRecording()
        lock.withLock { delegate = nil }
        return true
    }

    func initializePlayout() -> Bool { isPlayoutInitialized = true; return true }
    func startPlayout() -> Bool { isPlaying = true; return true }
    func stopPlayout() -> Bool { isPlaying = false; isPlayoutInitialized = false; return true }
    func initializeRecording() -> Bool { isRecordingInitialized = true; return true }

    func startRecording() -> Bool {
        lock.withLock {
            guard !isRecording else { return true }
            isRecording = true
            let c = NotificationCenter.default
            // Headphones, another app or a call change or stop the input; then it has to start anew.
            observers = [
                c.addObserver(forName: .AVAudioEngineConfigurationChange, object: nil, queue: nil) { [weak self] _ in self?.restart() },
                c.addObserver(forName: AVAudioSession.interruptionNotification, object: nil, queue: nil) { [weak self] n in
                    if n.userInfo?[AVAudioSessionInterruptionTypeKey] as? UInt == AVAudioSession.InterruptionType.ended.rawValue { self?.restart() }
                },
                c.addObserver(forName: AVAudioSession.mediaServicesWereResetNotification, object: nil, queue: nil) { [weak self] _ in self?.restart() },
            ]
            run()
            return true
        }
    }

    func stopRecording() -> Bool {
        lock.withLock {
            isRecording = false
            isRecordingInitialized = false
            observers.forEach(NotificationCenter.default.removeObserver)
            observers = []
            halt()
        }
        return true
    }

    private func restart() {
        // Not inside the notification: the engine is still busy with its change there.
        DispatchQueue.global().asyncAfter(deadline: .now() + 0.3) { [self] in
            lock.withLock {
                guard isRecording else { return }
                halt()
                run()
            }
        }
    }

    private func halt() {
        engine?.inputNode.removeTap(onBus: 0)
        engine?.stop()
        engine = nil
    }

    private func run() {
        try? AVAudioSession.sharedInstance().setActive(true)
        let e = AVAudioEngine()
        let format = e.inputNode.outputFormat(forBus: 0)
        guard let delegate, format.sampleRate > 0, format.channelCount > 0,
              let target = AVAudioFormat(commonFormat: .pcmFormatInt16, sampleRate: Self.rate, channels: 1, interleaved: true),
              let converter = AVAudioConverter(from: format, to: target) else { return retry() }
        let deliver = delegate.deliverRecordedData
        var position = 0.0
        e.inputNode.installTap(onBus: 0, bufferSize: AVAudioFrameCount(format.sampleRate / 50), format: format) { buffer, _ in
            let room = AVAudioFrameCount(Double(buffer.frameLength) * Self.rate / format.sampleRate) + 32
            guard let out = AVAudioPCMBuffer(pcmFormat: target, frameCapacity: room) else { return }
            var given = false
            converter.convert(to: out, error: nil) { _, status in
                status.pointee = given ? .noDataNow : .haveData
                defer { given = true }
                return given ? nil : buffer
            }
            guard out.frameLength > 0 else { return }
            var flags = AudioUnitRenderActionFlags()
            var time = AudioTimeStamp()
            time.mSampleTime = position
            time.mHostTime = mach_absolute_time()
            time.mFlags = [.sampleTimeValid, .hostTimeValid]
            position += Double(out.frameLength)
            _ = deliver(&flags, &time, 0, out.frameLength, out.audioBufferList, nil, nil)
        }
        do {
            try e.start()
            engine = e
        } catch {
            e.inputNode.removeTap(onBus: 0)
            retry()
        }
    }

    /// During a call the microphone is taken; try again until it is free.
    private func retry() {
        DispatchQueue.global().asyncAfter(deadline: .now() + 3) { [self] in
            lock.withLock { if isRecording, engine == nil { run() } }
        }
    }
}
