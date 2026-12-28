import { BatteryCharging, BatteryFull, BatteryLow, BatteryMedium } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import type { Camera } from '../lib/api'

/** How full a filming device is; nothing for cameras that do not say it. */
export function Battery({ camera: { battery: b } }: { camera: Camera }) {
  const { t } = useTranslation()
  if (!b) return null
  const Symbol = b.charging ? BatteryCharging : b.level > 70 ? BatteryFull : b.level > 20 ? BatteryMedium : BatteryLow
  const text = t(b.charging ? 'status.charging' : b.low ? 'status.batteryLow' : 'status.battery', { level: b.level })
  return <span className={`battery ${b.low ? 'low' : ''}`} role="img" aria-label={text} title={text}><Symbol size={18} aria-hidden />{b.level} %</span>
}
