import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import type { Point, Week } from '../lib/api'
import { day, duration } from '../lib/format'
import { Help } from './ui'

const DAY = 86400000
const STEPS = [10, 30, 60, 120, 300, 600, 900, 1800, 3600, 7200, 14400, 28800]

/** One value per recording over time, with the median of each week as a line. */
export function Chart({ title, help, points: all, weeks: allWeeks, value, share, open }: {
  title: string; help: string; points: Point[]; weeks: Week[]; value: 'quiet' | 'percent' | 'settled'; share?: boolean
  /** The value is only a lower limit there, with the words for the key. */
  open?: { is: (p: Point) => boolean; label: string }
}) {
  const { t, i18n } = useTranslation()
  const [over, setOver] = useState<(Point & { value: number }) | null>(null)
  // What nobody can say has no dot.
  const points = all.flatMap((p) => (p[value] === null ? [] : [{ ...p, value: p[value] }]))
  const weeks = allWeeks.flatMap((w) => (w[value] === null ? [] : [{ ...w, value: w[value] }]))
  const times = points.map((p) => Date.parse(p.start))
  // The middle of the week, but not where there is no recording yet.
  const middle = (w: Week) => Math.min(Math.max(...times), Math.max(Math.min(...times), Date.parse(w.start) + 3.5 * DAY))
  // Half a day of air, so that a single point does not sit on the edge.
  const from = Math.min(...times) - DAY / 2
  const to = Math.max(...times) + DAY / 2
  const top = Math.max(...points.map((p) => p.value))
  const step = share ? 25 : (STEPS.find((s) => top / s <= 4) ?? Math.ceil(top / 4 / 3600) * 3600)
  const max = share ? 100 : Math.max(step, Math.ceil(top / step) * step)
  const x = (at: number) => (100 * (at - from)) / (to - from)
  const y = (v: number) => (100 * v) / max
  const word = (v: number) => (share ? `${v} %` : duration(v))
  const date = (ms: number) => new Date(ms).toLocaleDateString(i18n.language, { day: 'numeric', month: 'short' })
  if (!points.length) return null
  const lines = Array.from({ length: Math.floor(max / step) + 1 }, (_, i) => i * step)
  return (
    <section className="card">
      <h2 className="row">{title}<Help>{help}</Help></h2>
      <div className="chart">
        <div className="y" aria-hidden>{lines.map((l) => <span key={l} style={{ bottom: `${y(l)}%` }}>{word(l)}</span>)}</div>
        <div className="plot">
          <svg viewBox="0 0 100 100" preserveAspectRatio="none" aria-hidden>
            {lines.map((l) => <line key={l} x1="0" x2="100" y1={100 - y(l)} y2={100 - y(l)} />)}
            <path d={weeks.map((w, i) => `${i ? 'L' : 'M'}${x(middle(w)).toFixed(2)} ${(100 - y(w.value)).toFixed(2)}`).join('')} />
          </svg>
          {points.map((p) => (
            <Link key={p.id} to={`/history/${p.id}`} className={open?.is(p) ? 'open' : ''} style={{ left: `${x(Date.parse(p.start))}%`, bottom: `${y(p.value)}%` }}
              aria-label={`${p.name || day(p.start)}: ${word(p.value)}`} onPointerEnter={() => setOver(p)} onPointerLeave={() => setOver(null)} onFocus={() => setOver(p)} onBlur={() => setOver(null)} />
          ))}
          {over && (
            <b className="tip" style={{ left: `clamp(80px, ${x(Date.parse(over.start))}%, calc(100% - 80px))`, bottom: `calc(${y(over.value)}% + 14px)` }}>
              {over.name || date(Date.parse(over.start))} · {word(over.value)}
            </b>
          )}
        </div>
        <div className="x" aria-hidden><span>{date(from + DAY / 2)}</span><span>{date(to - DAY / 2)}</span></div>
      </div>
      <p className="key">
        <span><i />{t('progress.one')}</span>
        {open && points.some(open.is) && <span><i className="open" />{open.label}</span>}
        {weeks.length > 1 && <span><i className="week" />{t('progress.week')}</span>}
      </p>
    </section>
  )
}
