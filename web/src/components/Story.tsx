import { Play } from 'lucide-react'
import { Fragment, useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { DoggofonEvent, SessionDetail } from '../lib/api'
import { clock, duration, eventName } from '../lib/format'
import { Tags } from './EventDialog'

function Still({ session, event }: { session: number; event: DoggofonEvent }) {
  const [broken, setBroken] = useState(false)
  if (broken) return null
  return (
    <span className="still">
      <img src={`/api/sessions/${session}/clips/${event.id}/still`} alt="" loading="lazy" onError={() => setBroken(true)} />
      <span className="playing"><Play size={20} aria-hidden /></span>
    </span>
  )
}

/** What happened, newest first, from coming home back to leaving. Sounds of the dog show a picture. */
export function Story({ session: s, onOpen }: { session: SessionDetail; onOpen: (e: DoggofonEvent) => void }) {
  const { t } = useTranslation()
  const several = Object.keys(s.cameras).length > 1
  const seconds = (e: DoggofonEvent) => Math.max(1, (Date.parse(e.end) - Date.parse(e.start)) / 1000)
  const events = [...s.events].sort((a, b) => Date.parse(b.start) - Date.parse(a.start))
  const rest = s.summary.settled > 0 ? Date.parse(s.start) + s.summary.settled * 1000 : 0
  // Where the moment belongs: after everything that began before it.
  const at = events.findIndex((e) => Date.parse(e.start) < rest)
  return (
    <ol className="story">
      {s.end && <li><time>{clock(s.end)}</time><span className="dot calm" /><div><strong>{t('story.back')}</strong><span className="quiet">{t('story.lasted', { time: duration(s.summary.seconds) })}</span></div></li>}
      {events.map((e, i) => (
        <Fragment key={e.id}>
        {rest > 0 && i === at && <li><time>{clock(new Date(rest).toISOString())}</time><span className="dot calm" /><div><strong>{t('story.settled')}</strong><span className="quiet">{t('story.after', { time: duration(s.summary.settled) })}</span></div></li>}
        <li>
          <time title={clock(e.start, true)}>{clock(e.start)}</time>
          <span className={`dot ${e.tone}`} />
          <button disabled={e.gap} onClick={() => onOpen(e)}>
            <span className="row">
              <span className="grow">
                <strong>{eventName(e)}</strong>
                <span className="quiet">{duration(seconds(e))}{several && `, ${e.views.length > 1 ? t('session.cameras', { count: e.views.length }) : s.cameras[e.camera]}`}{!e.clip && !e.gap && `, ${t('session.clipPending')}`}</span>
                <Tags labels={e.labels} />
              </span>
              {e.clip && e.tone !== 'sound' && <Play size={18} aria-hidden />}
            </span>
            {e.clip && e.tone === 'sound' && <Still session={s.id} event={e} />}
          </button>
        </li>
        </Fragment>
      ))}
      <li><time>{clock(s.start)}</time><span className="dot calm" /><div><strong>{t('home.alone')}</strong><span className="quiet">{Object.values(s.cameras).join(', ')}</span></div></li>
    </ol>
  )
}
