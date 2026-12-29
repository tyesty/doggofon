import { Camera as Symbol, Check, ChevronDown, LayoutGrid, Sparkles, VideoOff } from 'lucide-react'
import { useEffect, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import type { Camera } from '../lib/api'
import { here, type View } from '../lib/view'
import { Battery } from './Battery'
import { headline } from './CameraCard'

/** How often the small pictures are fetched again. */
const FRESH = 10_000

/** Counts up while somebody looks, so that a hidden page fetches nothing. */
function useTick(on: boolean) {
  const [tick, setTick] = useState(() => Date.now())
  useEffect(() => {
    if (!on) return
    const next = () => { if (!document.hidden) setTick(Date.now()) }
    const timer = setInterval(next, FRESH)
    document.addEventListener('visibilitychange', next)
    return () => {
      clearInterval(timer)
      document.removeEventListener('visibilitychange', next)
    }
  }, [on])
  return tick
}

/** The old picture stays until the next one is there. */
function Small({ id, tick }: { id: string; tick: number }) {
  const [broken, setBroken] = useState(0)
  if (broken === tick) return <Symbol size={24} aria-hidden />
  return <img src={`/api/cameras/${id}/picture?${tick}`} alt="" onError={() => setBroken(tick)} />
}

function Choice({ on, picture, name, onClick, children }: { on: boolean; picture: ReactNode; name: string; onClick: () => void; children: ReactNode }) {
  return (
    <button className={on ? 'on' : ''} aria-pressed={on} onClick={onClick}>
      <span className="small">{picture}</span>
      <strong>{name}</strong>
      <span className="state">{children}</span>
    </button>
  )
}

/** Chooses what the large picture shows. Cameras that are not connected wait behind one line. */
export function Cameras({ cameras, view: v, pictures }: { cameras: Camera[]; view: View; /** Pictures may be shown without being asked for. */ pictures: boolean }) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const there = cameras.filter(here)
  const away = cameras.filter((c) => !here(c))
  const several = there.length > 1
  const tick = useTick(several && pictures)
  const grid = v.view === 'grid'
  const state = (c: Camera) => <><span className={`dot ${headline(c).tone}`} />{t(headline(c).text)}</>
  return (
    <>
      {several ? (
        <div className="cameras" role="group" aria-label={t('nav.cameras')}>
          <Choice on={v.view === 'auto'} picture={<Sparkles size={24} aria-hidden />} name={t('status.auto')} onClick={() => v.pick('auto')}>{t('status.autoText')}</Choice>
          {there.map((c) => {
            // With several pictures a camera is shown or hidden, otherwise it becomes the large one.
            const on = grid ? v.tiles.includes(c) : c.id === v.view
            return (
              <Choice key={c.id} on={on} name={c.name} onClick={() => (grid ? v.toggle(c.id) : v.pick(c.id))} picture={<>
                {pictures && c.picture ? <Small id={c.id} tick={tick} /> : c.lost ? <VideoOff size={24} aria-hidden /> : <Symbol size={24} aria-hidden />}
                {grid && on && <span className="check"><Check size={14} aria-hidden /></span>}
                <Battery camera={c} />
              </>}>{state(c)}</Choice>
            )
          })}
          <Choice on={grid} picture={<LayoutGrid size={24} aria-hidden />} name={t('status.grid')} onClick={() => v.pick('grid')}>{t('status.gridText')}</Choice>
        </div>
      ) : there.map((c) => <p key={c.id} className="only"><strong>{c.name}</strong>{state(c)}<Battery camera={c} /></p>)}
      {away.length > 0 && cameras.length > 1 && (
        <div className="away">
          <button aria-expanded={open} onClick={() => setOpen(!open)}>{t(there.length ? 'status.away' : 'status.allAway', { n: away.length })}<ChevronDown size={18} aria-hidden /></button>
          {open && <ul>{away.map((c) => <li key={c.id}><span className="dot gap" />{c.name}</li>)}</ul>}
        </div>
      )}
    </>
  )
}
