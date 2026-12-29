import { Check, Eye, LayoutGrid, Sparkles, VideoOff } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { Camera } from '../lib/api'
import type { View } from '../lib/view'
import { Battery } from './Battery'
import { headline, LiveVideo } from './CameraCard'
import { Pad, Places } from './Steer'
import { Treat } from './Treat'
import { ErrorNote } from './ui'

/** One large picture. When the camera changes, the old picture stays until the new one is there. */
function Stage({ camera, named, onError }: { camera: Camera; named: boolean; onError: (e: Error | null) => void }) {
  const [front, setFront] = useState(camera)
  const [muted, setMuted] = useState(true)
  const list = front.id === camera.id ? [camera] : [front, camera]
  return (
    <div className="stage">
      {list.map((c) => (
        <div key={c.id} className={c.id === front.id ? '' : 'waiting'}>
          <LiveVideo id={c.id} muted={muted || c.id !== front.id} onMute={setMuted} onLive={() => c.id === camera.id && setFront(c)}>
            {c.steer && <Pad camera={c.id} onError={onError} />}
          </LiveVideo>
          {named && <span className="name">{c.name}</span>}
        </div>
      ))}
    </div>
  )
}

function Tiles({ list, focus, onPick }: { list: Camera[]; focus?: string; onPick: (id: string) => void }) {
  const { t } = useTranslation()
  if (!list.length) return <p className="quiet">{t('status.gridEmpty')}</p>
  return (
    <div className={`tiles ${list.length > 2 ? 'many' : ''}`}>
      {list.map((c) => (
        <button key={c.id} className={c.id === focus && list.length > 1 ? 'focus' : ''} aria-label={t('status.enlarge', { name: c.name })} onClick={() => onPick(c.id)}>
          {c.picture ? <LiveVideo id={c.id} plain /> : <span className="video"><span className="overlay">{t(headline(c).text)}</span></span>}
          <span className="name"><span className={`dot ${headline(c).tone}`} />{c.name}</span>
        </button>
      ))}
    </div>
  )
}

/** Says why there is nothing to see. */
function NoPicture({ cameras, one }: { cameras: Camera[]; one?: Camera }) {
  const { t } = useTranslation()
  const off = (c: Camera) => !c.picture && !c.sound
  const none = cameras.every(off)
  return (
    <div className="poster missing">
      <VideoOff size={34} aria-hidden />
      <strong>{none ? t('status.noneConnected') : one && off(one) ? t('status.notConnected', { name: one.name }) : t('status.soundOnly')}</strong>
      {none && <span className="quiet">{t('status.noneConnectedText')}</span>}
    </div>
  )
}

/** The live picture with everything that belongs to it. */
export function Live({ cameras, shown, view: v, open, dog }: { cameras: Camera[]; shown: Camera; view: View; open: boolean; dog: string }) {
  const { t } = useTranslation()
  // While somebody is at home the picture waits to be asked for, unless it is wanted at once.
  const [wanted, setWanted] = useState(false)
  const [error, setError] = useState<Error | null>(null)
  // It is about one press of an arrow, so it does not stay.
  useEffect(() => {
    if (!error) return
    const timer = setTimeout(() => setError(null), 6000)
    return () => clearTimeout(timer)
  }, [error])
  const several = cameras.length > 1
  const grid = v.view === 'grid'
  const any = grid ? cameras.some((c) => c.picture) : shown.picture
  const show = any && (open || wanted || v.direct)
  return (
    <section className="live">
      {!any ? <NoPicture cameras={cameras} one={grid ? undefined : shown} /> : !show ? (
        <button className="poster" onClick={() => setWanted(true)}><Eye size={26} aria-hidden />{t('status.watch')}</button>
      ) : grid ? <Tiles list={v.tiles} focus={shown.id} onPick={v.pick} /> : <Stage camera={shown} named={several} onError={setError} />}
      <ErrorNote error={error} />
      {show && !grid && shown.steer && <Places key={shown.id} camera={shown} dog={dog} />}
      {show && !grid && shown.treat && <Treat key={`treat-${shown.id}`} camera={shown} dog={dog} />}
      {several && (
        <div className="choice range" role="group" aria-label={t('status.views')}>
          {([['auto', Sparkles], ['grid', LayoutGrid]] as const).map(([id, Symbol]) => (
            <button key={id} className={v.view === id ? 'on' : ''} aria-pressed={v.view === id} onClick={() => v.pick(id)}><Symbol size={18} aria-hidden />{t(`status.${id}`)}</button>
          ))}
        </div>
      )}
      <div className="chips" role="group" aria-label={t('nav.cameras')}>
        {cameras.map((c) => {
          const h = headline(c)
          // With several pictures a camera is shown or hidden, otherwise it becomes the large one.
          const on = several && (grid ? v.tiles.includes(c) : c.id === v.view)
          return (
            <button key={c.id} className={`chip ${on ? 'on' : ''}`} aria-pressed={on} onClick={() => (grid ? v.toggle(c.id) : v.pick(c.id))}>
              {grid && on ? <Check size={16} aria-hidden /> : <span className={`dot ${h.tone}`} />}{c.name}<span className="quiet">{t(h.text)}</span><Battery camera={c} />
            </button>
          )
        })}
      </div>
      {cameras.some((c) => c.picture) && !cameras.some((c) => c.dog) && <p className="quiet">{t('status.noDog')}</p>}
      {shown.otherNames.length > 0 && <p className="others"><span className="dot other" />{shown.otherNames.join(', ')}</p>}
    </section>
  )
}
