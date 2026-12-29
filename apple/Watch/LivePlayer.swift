import AVFoundation
import Observation

/// Plays a camera as a stream over HTTP, because watchOS has no WebRTC. That is some seconds late.
@MainActor @Observable
final class LivePlayer {
    let player = AVPlayer()
    /// Seconds between what happens and what shows; nil until a picture is there.
    private(set) var behind: Int?
    /// Width by height of the picture.
    private(set) var shape: CGFloat = 16 / 9
    /// Off at first: nobody expects a watch to begin barking.
    var sound = false {
        didSet {
            player.isMuted = !sound
            if sound { try? AVAudioSession.sharedInstance().setActive(true) }
        }
    }

    init() {
        player.isMuted = true
        try? AVAudioSession.sharedInstance().setCategory(.playback, mode: .moviePlayback)
    }

    /// Plays until the task is cancelled, and begins again whenever the stream breaks or falls behind.
    func play(_ camera: String, _ credentials: Credentials) async {
        while !Task.isCancelled {
            behind = nil
            let item = AVPlayerItem(asset: Self.asset(camera, credentials))
            item.automaticallyPreservesTimeOffsetFromLive = true
            player.replaceCurrentItem(with: item)
            player.play()
            var moved = Date.now, at = CMTime.zero
            while !Task.isCancelled, item.status != .failed, Date.now.timeIntervalSince(moved) < 12, behind ?? 0 < 15 {
                try? await Task.sleep(for: .seconds(0.5))
                if item.currentTime() != at { at = item.currentTime(); moved = .now }
                if item.presentationSize.height > 0 { shape = item.presentationSize.width / item.presentationSize.height }
                if player.timeControlStatus == .playing, let shown = item.currentDate() { behind = max(0, Int(Date.now.timeIntervalSince(shown).rounded())) }
            }
            // The next camera may have taken over meanwhile.
            guard player.currentItem === item else { return }
            player.replaceCurrentItem(with: nil)
            behind = nil
            try? await Task.sleep(for: .seconds(1))
        }
    }

    /// The player loads by itself, so it gets the sign-in as the cookie of a browser.
    private static func asset(_ camera: String, _ c: Credentials) -> AVURLAsset {
        let url = c.server.appending(path: "api/cameras/\(camera)/live.m3u8")
        var parts: [HTTPCookiePropertyKey: Any] = [.name: "doggofon_session", .value: c.token, .domain: url.host() ?? "", .path: "/"]
        if url.scheme == "https" { parts[.secure] = "TRUE" }
        return AVURLAsset(url: url, options: HTTPCookie(properties: parts).map { [AVURLAssetHTTPCookiesKey: [$0]] })
    }
}
