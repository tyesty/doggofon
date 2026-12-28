type Manager = EventTarget & { level: number; charging: boolean }

/** Tells Doggofon how full this device is, until the returned function is called. Safari does not say it; the app does. */
export function reportBattery(camera: string): () => void {
  let over = false
  let clean = () => {}
  const get = (navigator as { getBattery?: () => Promise<Manager> }).getBattery
  void get?.call(navigator).then((b) => {
    if (over) return
    const send = () => void fetch(`/api/cameras/${camera}/battery`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ level: Math.round(b.level * 100), charging: b.charging }),
    }).catch(() => undefined)
    send()
    const timer = setInterval(send, 60_000)
    b.addEventListener('chargingchange', send)
    clean = () => {
      clearInterval(timer)
      b.removeEventListener('chargingchange', send)
    }
  }).catch(() => undefined)
  return () => {
    over = true
    clean()
  }
}
