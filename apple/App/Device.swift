import UIKit

/// What filming needs from this iPhone or iPad. The Mac has its own.
@MainActor
enum Device {
    static var name: String { UIDevice.current.name }

    static func stayAwake(_ on: Bool) {
        UIApplication.shared.isIdleTimerDisabled = on
        UIDevice.current.isBatteryMonitoringEnabled = on
    }

    /// The level in percent; nil while the system does not know it.
    static var battery: (level: Int, charging: Bool)? {
        let d = UIDevice.current
        guard d.batteryLevel >= 0 else { return nil }
        return (Int((d.batteryLevel * 100).rounded()), [.charging, .full].contains(d.batteryState))
    }
}
