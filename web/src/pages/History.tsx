import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Archive, ChevronRight, Play, Undo2, X } from 'lucide-react'
import { useDeferredValue, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useSearchParams } from 'react-router'
import { EventDialog, Tags, useLabels } from '../components/EventDialog'
import { ErrorNote } from '../components/ui'
import { api, type FoundEvent, type SessionRow } from '../lib/api'
import { clock, day, eventName } from '../lib/format'

/** Only what tells the sessions apart; everything else is on their own page. With mark, sessions from the archive are recognisable as such. */
function Sessions({ list, mark }: { list: SessionRow[]; mark?: boolean }) {
  const { t } = useTranslation()
  return (
    <ul className="card list">
      {list.map((s) => (
        <li key={s.id}>
          <Link to={`/history/${s.id}`}>
            <span className="grow">
              <strong>{s.name || day(s.start)}</strong>
              <span className="quiet">{s.name && `${day(s.start)}, `}{clock(s.start)}–{s.end ? clock(s.end) : t('session.running')}</span>
              {mark && s.archived && <Tags labels={[t('archive.title')]} />}
            </span>
            <ChevronRight size={18} aria-hidden />
          </Link>
        </li>
      ))}
    </ul>
  )
}

function Found({ q, label }: { q: string; label: string }) {
  const { t } = useTranslation()
  const [open, setOpen] = useState<FoundEvent | null>(null)
  const { data, error } = useQuery({
    queryKey: ['search', q, label],
    queryFn: () => api<{ sessions: SessionRow[]; events: FoundEvent[]; more: boolean }>('GET', `/search?${new URLSearchParams({ q, label })}`),
    placeholderData: keepPreviousData,
  })
  if (!data) return <ErrorNote error={error} />
  return (
    <>
      <ErrorNote error={error} />
      {!data.sessions.length && !data.events.length && <p className="quiet" role="status">{t('search.none')}</p>}
      {data.sessions.length > 0 && <><h2>{t('search.sessions')}</h2><Sessions list={data.sessions} mark /></>}
      {data.events.length > 0 && (
        <>
          <h2>{t('session.events')} ({data.events.length}{data.more && '+'})</h2>
          <ul className="card list">
            {data.events.map((e) => (
              <li key={e.id}>
                <button onClick={() => setOpen(e)}>
                  <span className={`dot ${e.tone}`} />
                  <span className="grow">
                    <strong>{eventName(e)}</strong>
                    <span className="quiet">{day(e.start)}, {clock(e.start, true)}{e.sessionName && `, ${e.sessionName}`}</span>
                    <Tags labels={e.labels} />
                  </span>
                  {e.clip && <Play size={18} aria-hidden />}
                </button>
              </li>
            ))}
          </ul>
          {data.more && <p className="quiet">{t('search.more')}</p>}
        </>
      )}
      {open && <EventDialog key={open.id} event={open} session={open.session} link onClose={() => setOpen(null)} />}
    </>
  )
}

export default function HistoryPage() {
  const { t } = useTranslation()
  // In the address, so that "back" returns to the results.
  const [params, setParams] = useSearchParams()
  const q = params.get('q') ?? ''
  const label = params.get('label') ?? ''
  const archive = params.has('archive')
  const set = (key: string, value: string) => setParams((p) => {
    if (value) p.set(key, value)
    else p.delete(key)
    return p
  }, { replace: true })
  const late = useDeferredValue(q.trim())
  const labels = useLabels()
  const { data, error } = useQuery({ queryKey: ['sessions', archive], queryFn: () => api<SessionRow[]>('GET', `/sessions${archive ? '?archived' : ''}`) })
  if (!data) return <ErrorNote error={error} />
  return (
    <>
      <div className="row">
        <h1 className="grow">{t(archive ? 'archive.title' : 'nav.history')}</h1>
        <button onClick={() => set('archive', archive ? '' : '1')}>
          {archive ? <Undo2 size={20} aria-hidden /> : <Archive size={20} aria-hidden />}{t(archive ? 'archive.back' : 'archive.title')}
        </button>
      </div>
      <div className="field"><input type="search" value={q} onChange={(e) => set('q', e.target.value)} placeholder={t('search.placeholder')} aria-label={t('search.title')} /></div>
      {(labels.length > 0 || label) && (
        <div className="chips" role="group" aria-label={t('label.title')}>
          {(label && !labels.some((l) => l.name === label) ? [{ name: label, count: 0 }, ...labels] : labels).map((l) => (
            <button key={l.name} className={`chip ${l.name === label ? 'on' : ''}`} aria-pressed={l.name === label} onClick={() => set('label', l.name === label ? '' : l.name)}>
              {l.name}{l.name === label ? <X size={15} aria-hidden /> : <span className="quiet">{l.count}</span>}
            </button>
          ))}
        </div>
      )}
      {late || label ? <Found q={late} label={label} /> : data.length ? <Sessions list={data} />
        : <div className="empty"><h2>{t(archive ? 'archive.empty' : 'history.empty')}</h2><p>{t(archive ? 'archive.emptyText' : 'history.emptyText')}</p></div>}
    </>
  )
}
