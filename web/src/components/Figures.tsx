import { useTranslation } from 'react-i18next'
import type { Summary } from '../lib/api'
import { duration } from '../lib/format'

export function Figures({ summary: s, others = [] }: { summary: Summary; others?: { name: string; count: number }[] }) {
  const { t } = useTranslation()
  const moving = s.totals.moving
  return (
    <dl className="figures">
      <div><dt>{t('session.longestCalm')}</dt><dd>{duration(s.longestCalm)}</dd></div>
      <div><dt>{t('session.sounds')}</dt><dd>{t('session.times', { count: s.sounds.episodes })}</dd></div>
      <div><dt>{t('session.firstSound')}</dt><dd>{s.firstSound < 0 ? t('session.none') : duration(s.firstSound)}</dd></div>
      <div><dt>{t('session.movement')}</dt><dd>{duration(moving?.seconds ?? 0)}</dd></div>
      {others.map((o) => <div key={o.name}><dt>{o.name}</dt><dd>{t('session.times', { count: o.count })}</dd></div>)}
      {s.unknown > 0 && <div><dt>{t('session.unknown')}</dt><dd>{duration(s.unknown)}</dd></div>}
    </dl>
  )
}
