import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ChevronRight, DoorClosed, Pencil } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate } from 'react-router'
import { Chart } from '../components/Chart'
import { Dialog, ErrorNote, Help } from '../components/ui'
import { api, useAdmin, type Label, type Progress, type Training } from '../lib/api'
import { day, duration } from '../lib/format'

function Goal({ goal, onClose }: { goal: number; onClose: () => void }) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const save = useMutation({
    mutationFn: (goal: number) => api<Training>('PUT', '/training', { goal }),
    onSuccess: (d) => { client.setQueryData(['training'], d); onClose() },
  })
  const submit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    const f = new FormData(e.currentTarget)
    save.mutate(Number(f.get('h')) * 3600 + Number(f.get('m')) * 60)
  }
  return (
    <Dialog title={t('training.goalEdit')} onClose={onClose}>
      <form onSubmit={submit}>
        <p>{t('training.goalText')}</p>
        <div className="row">
          <label className="field grow">{t('training.hours')}<input name="h" type="number" inputMode="numeric" min={0} max={12} required defaultValue={Math.floor(goal / 3600)} autoFocus /></label>
          <label className="field grow">{t('training.minutes')}<input name="m" type="number" inputMode="numeric" min={0} max={59} required defaultValue={Math.floor((goal % 3600) / 60)} /></label>
        </div>
        <ErrorNote error={save.error} />
        <div className="actions">
          <button type="button" onClick={onClose}>{t('cameras.cancel')}</button>
          <button className="primary" disabled={save.isPending}>{t('admin.save')}</button>
        </div>
      </form>
    </Dialog>
  )
}

function TrainingCard({ alone }: { alone: boolean }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const client = useQueryClient()
  const [editing, setEditing] = useState(false)
  const admin = useAdmin()
  const { data, error } = useQuery({ queryKey: ['training'], queryFn: () => api<Training>('GET', '/training') })
  const start = useMutation({
    mutationFn: (target: number) => api('POST', '/session/start', { target }),
    onSuccess: () => { void client.invalidateQueries(); void navigate('/') },
  })
  if (!data) return <ErrorNote error={error} />
  return (
    <>
      <section className="card stack">
        <div className="row">
          <h2 className="row grow">{t('training.title')}<Help>{t('training.help')}</Help></h2>
          {admin ? <button onClick={() => setEditing(true)}>{t('training.goal')}: {duration(data.goal)}<Pencil size={16} aria-label={t('training.goalEdit')} /></button> : <span className="quiet">{t('training.goal')}: {duration(data.goal)}</span>}
        </div>
        <div className="split">
          <div>
            <span className="quiet">{t('training.next')}</span>
            <p className="next">{duration(data.next)}</p>
          </div>
          <button className="primary big" disabled={alone || start.isPending} onClick={() => start.mutate(data.next)}><DoorClosed size={22} aria-hidden />{t('training.start')}</button>
        </div>
        <p>{alone ? t('training.running') : t(`training.reason.${data.reason}`)}</p>
        {data.best > 0 && <p className="quiet">{t('training.best', { time: duration(data.best) })}</p>}
        <ErrorNote error={start.error} />
      </section>
      {data.trials.length > 0 && (
        <section className="stack">
          <h2>{t('training.last')}</h2>
          <ul className="card list">
            {data.trials.slice(0, 5).map((v) => {
              const loud = v.first >= 0 && v.first < v.target
              const early = !loud && v.lasted < v.target * 0.95
              return (
                <li key={v.id}>
                  <Link to={`/history/${v.id}`}>
                    <span className={`dot ${loud ? 'sound' : early ? 'gap' : 'calm'}`} />
                    <span className="grow">
                      <strong>{t('training.target', { time: duration(v.target) })}</strong>
                      <span className="quiet">{day(v.start)}, {loud ? t('training.sound', { time: duration(v.first) }) : t(early ? 'training.early' : 'training.ok')}</span>
                    </span>
                    <ChevronRight size={18} aria-hidden />
                  </Link>
                </li>
              )
            })}
          </ul>
        </section>
      )}
      {editing && <Goal goal={data.goal} onClose={() => setEditing(false)} />}
    </>
  )
}

function Bars({ list, all }: { list: Label[]; all: number }) {
  const { t } = useTranslation()
  return (
    <ul className="bars">
      {list.map((v) => (
        <li key={v.name}>
          <span>{v.name}</span>
          <span className="quiet">{t('progress.share', { count: v.count, all })}</span>
          <div><i style={{ width: `${(100 * v.count) / all}%` }} /></div>
        </li>
      ))}
    </ul>
  )
}

function Triggers({ data }: { data: Progress }) {
  const { t } = useTranslation()
  return (
    <section className="card stack">
      <h2 className="row">{t('progress.triggers')}<Help>{t('progress.triggersHelp')}</Help></h2>
      {data.sounds === 0 ? <p className="quiet">{t('progress.noSounds')}</p>
        : !data.triggers.length ? <p className="quiet">{t('progress.noTriggers')}</p>
        : <Bars list={[...data.triggers, ...(data.unclear ? [{ name: t('progress.unclear'), count: data.unclear }] : [])]} all={data.sounds} />}
      {data.labels.length > 0 && <><h3>{t('progress.labelled')}</h3><Bars list={data.labels} all={data.sounds} /></>}
    </section>
  )
}

const RANGES = [['weeks4', 28], ['months3', 92], ['all', Infinity]] as const

export default function ProgressPage({ alone }: { alone: boolean }) {
  const { t } = useTranslation()
  const [range, setRange] = useState<string>('months3')
  const { data, error } = useQuery({ queryKey: ['progress'], queryFn: () => api<Progress>('GET', '/progress') })
  const [now] = useState(() => Date.now())
  const days = RANGES.find((r) => r[0] === range)![1]
  const recent = (v: { start: string }) => now - Date.parse(v.start) < days * 86400000
  const points = data?.sessions.filter(recent) ?? []
  // A week belongs to the range as soon as one of its recordings does.
  const weeks = points.length ? (data?.weeks.filter((w) => Date.parse(w.start) + 7 * 86400000 > Date.parse(points[0].start)) ?? []) : []
  return (
    <>
      <h1>{t('progress.title')}</h1>
      <ErrorNote error={error} />
      <TrainingCard alone={alone} />
      {data && !data.sessions.length && <div className="empty"><h2>{t('progress.empty')}</h2><p>{t('progress.emptyText')}</p></div>}
      {data && data.sessions.length > 0 && (
        <>
          <div className="choice range" role="radiogroup" aria-label={t('progress.range')}>
            {RANGES.map(([id]) => <label key={id}><input type="radio" name="range" checked={range === id} onChange={() => setRange(id)} />{t(`progress.${id}`)}</label>)}
          </div>
          {!points.length && <p className="quiet">{t('progress.none')}</p>}
          {points.length > 0 && (
            <>
              <Chart title={t('progress.settled')} help={t('progress.settledHelp')} points={points} weeks={weeks} value="settled" open={{ is: (p) => p.restless, label: t('progress.restless') }} />
              <Chart title={t('progress.quiet')} help={t('progress.quietHelp')} points={points} weeks={weeks} value="quiet" open={{ is: (p) => p.silent, label: t('progress.silent') }} />
              <Chart title={t('progress.calm')} help={t('progress.calmHelp')} points={points} weeks={weeks} value="percent" share />
            </>
          )}
          <Triggers data={data} />
        </>
      )}
    </>
  )
}
