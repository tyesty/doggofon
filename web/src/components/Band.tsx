import type { DoggofonEvent, SessionDetail } from '../lib/api'
import { clock } from '../lib/format'

/** The whole time in one strip, all cameras together: calm unless something lies on it. */
export function Band({ session, end, onOpen, label }: { session: SessionDetail; end: number; onOpen?: (e: DoggofonEvent) => void; label: string }) {
  const start = Date.parse(session.start)
  const span = Math.max(1, end - start)
  const x = (at: number) => (100 * Math.min(span, Math.max(0, at - start))) / span
  const place = (e: DoggofonEvent) => ({ left: `${x(Date.parse(e.start))}%`, width: `max(4px, ${x(Date.parse(e.end)) - x(Date.parse(e.start))}%)` })
  const of = (test: (e: DoggofonEvent) => boolean) => session.events.filter(test)
  // A camera that joined late saw nothing before that; an empty strip would look calm.
  const late = Math.max(0, ...Object.keys(session.cameras).map((id) => {
    const seen = [...session.samples.filter((s) => s.camera === id).map((s) => s.at), ...session.events.filter((e) => e.camera === id).map((e) => e.start)]
    const first = Math.min(end, ...seen.map((iso) => Date.parse(iso)))
    return first - start > 15000 ? x(first) : 0
  }))
  return (
    <div className="band" role="img" aria-label={label}>
      {late > 0 && <i className="gapmark" style={{ left: 0, width: `${late}%` }} />}
      {of((e) => e.gap).map((e) => <i key={e.id} className="gapmark" style={place(e)} />)}
      {['motion', 'other', 'sound'].flatMap((tone) => of((e) => !e.gap && e.tone === tone)).map((e) => (
        <i key={e.id} className={`beat ${e.tone}`} style={place(e)} title={`${e.name}, ${clock(e.start, true)}`} onClick={onOpen && (() => onOpen(e))} />
      ))}
    </div>
  )
}
