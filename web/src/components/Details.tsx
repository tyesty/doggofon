import { Camera, Film, Smartphone, Target } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import type { SessionDetail } from '../lib/api'
import { day, duration, megabytes } from '../lib/format'
import { Row } from './Row'
import { Help } from './ui'

const icons = { phone: Smartphone, camera: Camera, film: Film }

/** What a recording was made with. */
export function Details({ session }: { session: SessionDetail }) {
  const { t } = useTranslation()
  const d = session.details
  return (
    <>
      <h2>{t('details.title')}<Help>{t('details.help')}</Help></h2>
      <ul className="card list">
        {d.cameras.map((c) => {
          const Symbol = icons[c.icon] ?? Camera
          return <Row key={c.id} icon={<Symbol size={20} />} title={c.name}
            text={[c.kindName, t('details.events', { count: c.events }), c.missing > 0 ? t('details.missing', { time: duration(c.missing) }) : '']}
            value={t('details.signal', { percent: c.signal })} />
        })}
        {session.target > 0 && <Row icon={<Target size={20} />} title={t('details.training')} text={[t('details.lasted', { time: duration(session.summary.seconds) })]} value={duration(session.target)} />}
        <Row icon={<Film size={20} />} title={t('details.clips', { count: d.clips })}
          text={[d.until ? t('details.until', { date: day(d.until) }) : '', d.kept > 0 ? t('details.kept', { count: d.kept }) : '']} value={d.clips ? megabytes(d.bytes) : ''} />
      </ul>
    </>
  )
}
