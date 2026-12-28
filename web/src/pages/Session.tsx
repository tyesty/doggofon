import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Archive, ArchiveRestore, Pencil, Share, Trash2 } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate, useParams } from 'react-router'
import { Band } from '../components/Band'
import { Details } from '../components/Details'
import { EventDialog } from '../components/EventDialog'
import { Figures } from '../components/Figures'
import { Story } from '../components/Story'
import { Axis, Timeline } from '../components/Timeline'
import { Confirm, Dialog, ErrorNote, Help, More } from '../components/ui'
import { api, useAdmin, type DoggofonEvent, type SessionDetail } from '../lib/api'
import { clock, day, duration } from '../lib/format'

function Rename({ id, name, onClose }: { id: string; name: string; onClose: () => void }) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const save = useMutation({
    mutationFn: (name: unknown) => api('PUT', `/sessions/${id}`, { name }),
    onSuccess: async () => {
      void client.invalidateQueries({ queryKey: ['sessions'] })
      void client.invalidateQueries({ queryKey: ['search'] })
      await client.invalidateQueries({ queryKey: ['session', Number(id)] })
      onClose()
    },
  })
  const submit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    save.mutate(new FormData(e.currentTarget).get('name'))
  }
  return (
    <Dialog title={t('session.rename')} onClose={onClose}>
      <form onSubmit={submit}>
        <label className="field">{t('session.name')}<input name="name" defaultValue={name} maxLength={60} placeholder={t('session.namePlaceholder')} autoComplete="off" autoFocus /></label>
        <ErrorNote error={save.error} />
        <div className="actions">
          <button type="button" onClick={onClose}>{t('cameras.cancel')}</button>
          <button className="primary" disabled={save.isPending}>{t('admin.save')}</button>
        </div>
      </form>
    </Dialog>
  )
}

/** The report as text, to pass on. Pictures and sound are not part of it. */
function Report({ id, onClose }: { id: number; onClose: () => void }) {
  const { t } = useTranslation()
  const [copied, setCopied] = useState(false)
  const { data, error } = useQuery({ queryKey: ['report', id], queryFn: () => api<{ text: string }>('GET', `/sessions/${id}/report`), gcTime: 0 })
  return (
    <Dialog title={t('report.title')} onClose={onClose}>
      <ErrorNote error={error} />
      <p className="report">{data?.text}</p>
      <div className="actions">
        <button onClick={onClose}>{t('cameras.close')}</button>
        <button disabled={!data} onClick={() => void navigator.clipboard.writeText(data!.text).then(() => setCopied(true))}>{t(copied ? 'account.copied' : 'report.copy')}</button>
        {!!navigator.share && <button className="primary" disabled={!data} onClick={() => void navigator.share({ text: data!.text }).catch(() => undefined)}>{t('report.share')}</button>}
      </div>
    </Dialog>
  )
}

export default function SessionPage({ running }: { running?: number }) {
  const { t } = useTranslation()
  const { id } = useParams()
  const navigate = useNavigate()
  const client = useQueryClient()
  const [event, setEvent] = useState<DoggofonEvent | null>(null)
  const [naming, setNaming] = useState(false)
  const [asking, setAsking] = useState(false)
  const admin = useAdmin()
  const [sharing, setSharing] = useState(false)
  const active = running === Number(id)
  const { data, error } = useQuery({
    queryKey: ['session', Number(id)],
    queryFn: () => api<SessionDetail>('GET', `/sessions/${id}`),
    // Clips of the last events arrive a few seconds after the end.
    refetchInterval: (q) => {
      const d = q.state.data
      return active || (d?.end && Date.now() - Date.parse(d.end) < 60000) ? 5000 : false
    },
  })
  const remove = useMutation({
    mutationFn: () => api('DELETE', `/sessions/${id}`),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: ['sessions'] })
      void navigate('/history')
    },
  })
  const archive = useMutation({
    mutationFn: (archived: boolean) => api('PUT', `/sessions/${id}/archive`, { archived }),
    onSuccess: async (_, archived) => {
      void client.invalidateQueries({ queryKey: ['search'] })
      void client.invalidateQueries({ queryKey: ['session', Number(id)] })
      await client.invalidateQueries({ queryKey: ['sessions'] })
      if (archived) void navigate('/history')
    },
  })
  if (!data) return <ErrorNote error={error} />
  const end = data.end ? Date.parse(data.end) : Date.parse(data.start) + data.summary.seconds * 1000
  return (
    <>
      <div className="row">
        <div className="grow">
          <h1>{data.name || t('session.title', { date: day(data.start) })}</h1>
          <p className="quiet">{data.name && `${day(data.start)}, `}{clock(data.start)}–{data.end ? clock(data.end) : t('session.running')}, {duration(data.summary.seconds)}</p>
        </div>
        {data.end && <button className="icon" aria-label={t('report.share')} title={t('report.share')} onClick={() => setSharing(true)}><Share size={20} aria-hidden /></button>}
        <More>
          <button onClick={() => setNaming(true)}><Pencil size={20} aria-hidden />{t('session.rename')}</button>
          {data.end && (
            <>
              <button disabled={archive.isPending} onClick={() => archive.mutate(!data.archived)}>
                {data.archived ? <ArchiveRestore size={20} aria-hidden /> : <Archive size={20} aria-hidden />}{t(data.archived ? 'archive.restore' : 'archive.do')}
              </button>
              {admin && <button onClick={() => setAsking(true)}><Trash2 size={20} aria-hidden />{t('session.delete')}</button>}
            </>
          )}
        </More>
      </div>
      <div className="two">
        <div className="stack wide">
          <section className="card sum">
            <p className="percent"><strong>{data.summary.percent} %</strong> {t('session.calmWord')}<Help>{t('session.helpCalm')}</Help></p>
            <Band session={data} end={end} onOpen={setEvent} label={t('session.bandLabel', { percent: data.summary.percent, count: data.summary.sounds.episodes })} />
            <Axis start={Date.parse(data.start)} end={end} />
            {data.headline && <p className="headline">{data.headline}</p>}
            {(data.summary.settled >= 0 || data.summary.restless) && (
              <p className="row tight"><span>
                {data.summary.settled > 0 ? t('session.settled', { time: duration(data.summary.settled), clock: clock(new Date(Date.parse(data.start) + data.summary.settled * 1000).toISOString()) })
                  : t(data.summary.settled === 0 ? 'session.settledAtOnce' : data.end ? 'session.restless' : 'session.restlessYet')}
              </span><Help>{t('session.settledHelp')}</Help></p>
            )}
          </section>
          <section className="card">
            <h2>{t('session.events')}</h2>
            <Story session={data} onOpen={setEvent} />
          </section>
        </div>
        <div className="stack">
          <section className="card"><Figures summary={data.summary} others={data.others} /></section>
          <Details session={data} />
          <details className="card curves">
            <summary>{t('session.curves')}</summary>
            <Timeline session={data} end={end} onOpen={setEvent} />
          </details>
        </div>
      </div>
      {event && <EventDialog key={event.id} event={event} session={data.id} onClose={() => setEvent(null)} />}
      {naming && <Rename id={String(data.id)} name={data.name} onClose={() => setNaming(false)} />}
      {sharing && <Report id={data.id} onClose={() => setSharing(false)} />}
      {asking && (
        <Confirm title={t('session.deleteTitle')} text={t('session.deleteText', { date: day(data.start) })} action={t('session.delete')}
          busy={remove.isPending} onConfirm={() => remove.mutate()} onClose={() => setAsking(false)} />
      )}
      <ErrorNote error={remove.error ?? archive.error} />
    </>
  )
}
