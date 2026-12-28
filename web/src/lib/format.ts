import i18n from '../i18n'

export function clock(iso: string, seconds = false) {
  return new Date(iso).toLocaleTimeString(i18n.language, { hour: '2-digit', minute: '2-digit', second: seconds ? '2-digit' : undefined })
}

export function day(iso: string) {
  return new Date(iso).toLocaleDateString(i18n.language, { weekday: 'long', day: 'numeric', month: 'long' })
}

/** The name of an event; sounds bring theirs from the server. */
export function eventName(e: { kind: string; name: string }) {
  return e.name || i18n.t(`kind.${e.kind}`)
}

export function duration(seconds: number) {
  const t = i18n.t
  const s = Math.max(0, Math.round(seconds))
  if (s < 60) return `${s} ${t('unit.s')}`
  const min = Math.floor(s / 60)
  if (min < 10 && s % 60) return `${min} ${t('unit.min')} ${s % 60} ${t('unit.s')}`
  if (min < 60) return `${min} ${t('unit.min')}`
  return `${Math.floor(min / 60)} ${t('unit.h')}${min % 60 ? ` ${min % 60} ${t('unit.min')}` : ''}`
}

/** Round tick times that fit the length, at most about six. */
export function ticks(start: number, end: number): number[] {
  const steps = [10, 30, 60, 120, 300, 600, 900, 1800, 3600, 7200, 14400].map((s) => s * 1000)
  const step = steps.find((s) => (end - start) / s <= 6) ?? 28800 * 1000
  const offset = new Date(start).getTimezoneOffset() * 60000
  const out = []
  for (let t = Math.ceil((start - offset) / step) * step + offset; t <= end; t += step) out.push(t)
  return out
}

export function megabytes(bytes: number) {
  const mb = bytes / 1e6
  if (mb >= 1000) return `${(mb / 1000).toLocaleString(i18n.language, { maximumFractionDigits: mb < 1e4 ? 1 : 0 })} GB`
  return `${mb.toLocaleString(i18n.language, { maximumFractionDigits: mb < 10 ? 1 : 0 })} MB`
}
