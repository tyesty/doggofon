import AVFoundation
import IOKit.ps

/// What filming needs from this Mac.
@MainActor
enum Device {
    static var name: String { Host.current().localizedName ?? "Mac" }

    private static var activity: (any NSObjectProtocol)?

    /// The screen may turn off, the Mac itself goes on.
    static func stayAwake(_ on: Bool) {
        if let activity { ProcessInfo.processInfo.endActivity(activity) }
        activity = on ? ProcessInfo.processInfo.beginActivity(options: [.userInitiated, .idleSystemSleepDisabled], reason: "Doggofon") : nil
    }

    /// The level in percent; nil on a Mac without a battery.
    static var battery: (level: Int, charging: Bool)? {
        let info = IOPSCopyPowerSourcesInfo().takeRetainedValue()
        for source in IOPSCopyPowerSourcesList(info).takeRetainedValue() as [CFTypeRef] {
            guard let d = IOPSGetPowerSourceDescription(info, source)?.takeUnretainedValue() as? [String: Any],
                  d[kIOPSTypeKey] as? String == kIOPSInternalBatteryType,
                  let now = d[kIOPSCurrentCapacityKey] as? Int, let full = d[kIOPSMaxCapacityKey] as? Int, full > 0 else { continue }
            return (now * 100 / full, d[kIOPSPowerSourceStateKey] as? String == kIOPSACPowerValue)
        }
        return nil
    }

    /// The one built in comes first. Not an iPhone that macOS lends as a camera: it would go away
    /// with its owner, and it can film for Doggofon by itself.
    static var cameras: [AVCaptureDevice] {
        AVCaptureDevice.DiscoverySession(deviceTypes: [.builtInWideAngleCamera, .external], mediaType: .video, position: .unspecified).devices
            .filter { !$0.isContinuityCamera }
            .sorted { $0.deviceType == .builtInWideAngleCamera && $1.deviceType != .builtInWideAngleCamera }
    }

    /// The version for one camera kept its choice under other names.
    static func takeOver() {
        let d = UserDefaults.standard
        guard let id = d.string(forKey: "camera") else { return }
        let old = d.string(forKey: "captureDevice") ?? ""
        guard let device = old.isEmpty ? cameras.first?.uniqueID : old else { return }
        Shot.keep(id, for: device)
        Shot.keep(nil, for: "")
        Choice.save([Choice(device: device, name: d.string(forKey: "cameraName") ?? name, on: true)])
        d.removeObject(forKey: "captureDevice")
        d.removeObject(forKey: "cameraName")
    }
}

/// A camera of this Mac and whether it films for Doggofon.
struct Choice: Codable, Identifiable, Equatable {
    let device: String
    var name: String
    var on: Bool
    var id: String { device }

    static func save(_ list: [Choice]) { UserDefaults.standard.set(try? JSONEncoder().encode(list), forKey: "cameras") }

    /// What was chosen before, also of cameras that are unplugged, and whatever is new.
    @MainActor static func load() -> [Choice] {
        let kept = UserDefaults.standard.data(forKey: "cameras").flatMap { try? JSONDecoder().decode([Choice].self, from: $0) } ?? []
        let there = Device.cameras.enumerated().map { i, c in
            // The camera built in films unless somebody decided otherwise.
            let own = c.deviceType == .builtInWideAngleCamera
            return kept.first { $0.device == c.uniqueID } ?? Choice(device: c.uniqueID, name: i == 0 ? Device.name : c.localizedName, on: own)
        }
        return there + kept.filter { k in k.on && !there.contains { $0.device == k.device } }
    }
}
