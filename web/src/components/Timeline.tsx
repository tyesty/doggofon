import { useMemo, useState, type PointerEvent } from 'react'
import { useTranslation } from 'react-i18next'
import type { DoggofonEvent, Sample, SessionDetail } from '../lib/api'
import { clock, duration, eventName, ticks } from '../lib/format'

type Props = { session: SessionDetail; end: number; onOpen: (e: DoggofonEvent) => void }

const FLOOR = -70
const CEIL = -5

function curve(samples: Sample[], x: (iso: string) => number) {
  // A hole in the samples stays a hole in the line.
  let d = ''
  let last = 0
  for (const s of samples) {
    const at = Date.parse(s.at)
    const y = 100 - (100 * (Math.min(CEIL, Math.max(FLOOR, s.level)) - FLOOR)) / (CEIL - FLOOR)
    d += `${last && at - last < 25000 ? 'L' : 'M'}${x(s.at).toFixed(2)} ${y.toFixed(1)}`
    last = at
  }
  return d
}

function Lanes({ session, end, onOpen, camera }: Props & { camera: string }) {
  const { t } = useTranslation()
  const start = Date.parse(session.start)
  const x = (iso: string) => (100 * (Date.parse(iso) - start)) / Math.max(1, end - start)
  // One event can have been noticed by several cameras, each at its own time.
  const events = session.events.flatMap((e) => e.parts.filter((p) => p.camera === camera).map((p, i) => ({ ...e, start: p.start, end: p.end, key: `${e.id}-${i}` })))
  const samples = useMemo(() => session.samples.filter((s) => s.camera === camera), [session.samples, camera])
  // A camera that joined late saw nothing before that; an empty lane would look calm.
  const first = Math.min(...[...samples.map((s) => s.at), ...events.map((e) => e.start)].map((iso) => Date.parse(iso)), end)
  const late = first - start > 15000 ? (100 * (first - start)) / (end - start) : 0
  const [hover, setHover] = useState<number | null>(null)
  const near = hover === null ? undefined : samples.reduce<Sample | undefined>((a, b) =>
    !a || Math.abs(Date.parse(b.at) - hover) < Math.abs(Date.parse(a.at) - hover) ? b : a, undefined)
  const move = (e: PointerEvent<HTMLDivElement>) => {
    const r = e.currentTarget.getBoundingClientRect()
    setHover(start + ((end - start) * (e.clientX - r.left)) / r.width)
  }
  const lane = (name: string, list: typeof events, tone: string) => (
    <div className="lane">
      <span>{name}</span>
      <div>
        {late > 0 && <i className="gapmark" style={{ left: 0, width: `${late}%` }} title={t('session.gap')} />}
        {events.filter((e) => e.gap).map((e) => (
          <i key={e.key} className="gapmark" style={{ left: `${x(e.start)}%`, width: `${x(e.end) - x(e.start)}%` }} title={`${eventName(e)}, ${clock(e.start, true)}`} />
        ))}
        {list.map((e) => (
          <button
            key={e.key}
            className={`mark ${tone}`}
            style={{ left: `${x(e.start)}%`, width: `max(6px, ${x(e.end) - x(e.start)}%)` }}
            title={`${eventName(e)}, ${clock(e.start, true)}, ${duration((Date.parse(e.end) - Date.parse(e.start)) / 1000 || 1)}`}
            onClick={() => onOpen(e)}
          />
        ))}
      </div>
    </div>
  )
  return (
    <>
      {lane(t('session.sounds'), events.filter((e) => e.tone === 'sound'), 'sound')}
      {lane(t('session.movement'), events.filter((e) => e.tone === 'motion'), 'motion')}
      {session.others.length > 0 && lane(t('session.others'), events.filter((e) => e.tone === 'other'), 'other')}
      <div className="lane tall">
        <span>{t('session.level')}</span>
        <div onPointerMove={move} onPointerLeave={() => setHover(null)}>
          <svg viewBox="0 0 100 100" preserveAspectRatio="none" aria-hidden><path d={curve(samples, x)} /></svg>
          {near && (
            <>
              <i className="cross" style={{ left: `${x(near.at)}%` }} />
              <b className="tip" style={{ left: `clamp(60px, ${x(near.at)}%, calc(100% - 60px))` }}>
                {clock(near.at, true)} · {near.level > -99 ? `${Math.round(near.level)} dB` : t('session.gap')}
              </b>
            </>
          )}
        </div>
      </div>
    </>
  )
}

export function Axis({ start, end }: { start: number; end: number }) {
  return (
    <div className="axis">
      {ticks(start, end).map((at) => {
        const left = (100 * (at - start)) / (end - start)
        return left > 4 && left < 96 && <time key={at} style={{ left: `${left}%` }}>{clock(new Date(at).toISOString(), end - start < 300000)}</time>
      })}
    </div>
  )
}

export function Timeline(p: Props) {
  const { t } = useTranslation()
  const start = Date.parse(p.session.start)
  const cameras = Object.entries(p.session.cameras).sort((a, b) => a[1].localeCompare(b[1]))
  return (
    <div className="timeline">
      {cameras.map(([id, name]) => (
        <section key={id}>
          {cameras.length > 1 && <h3>{name}</h3>}
          <Lanes {...p} camera={id} />
        </section>
      ))}
      <div className="lane"><span /><Axis start={start} end={p.end} /></div>
      {p.session.events.some((e) => e.gap) && <p className="legend"><i className="gapmark" />{t('session.gap')}</p>}
    </div>
  )
}
