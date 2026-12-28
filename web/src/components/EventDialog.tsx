import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Plus, X } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api, type DoggofonEvent, type Label } from '../lib/api'
import { clock, duration, eventName } from '../lib/format'
import { Dialog, ErrorNote, Help } from './ui'

/** Labels in use, the most used first. */
export function useLabels() {
  return useQuery({ queryKey: ['labels'], queryFn: () => api<Label[]>('GET', '/labels') }).data ?? []
}

/** The clip of an event and the labels people give it. */
export function EventDialog({ event, session, link, onClose }: { event: DoggofonEvent; session: number; link?: boolean; onClose: () => void }) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const [labels, setLabels] = useState(event.labels)
  const [text, setText] = useState('')
  const views = event.views.filter((v) => v.clip)
  const [view, setView] = useState(event.id)
  const known = useLabels().filter((l) => !labels.includes(l.name)).slice(0, 8)
  const save = useMutation({
    mutationFn: (next: string[]) => api<{ labels: string[] }>('PUT', `/events/${event.id}/labels`, { labels: next }),
    onSuccess: (r) => {
      setLabels(r.labels)
      setText('')
      for (const key of ['labels', 'session', 'sessions', 'search']) void client.invalidateQueries({ queryKey: [key] })
    },
  })
  const suggested = labels.length === 0 ? event.suggested : ''
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (text.trim()) save.mutate([...labels, text])
  }
  return (
    <Dialog title={`${eventName(event)}, ${clock(event.start, true)}`} onClose={onClose}>
      {event.clip ? <video className="clip" src={`/api/sessions/${session}/clips/${view}`} controls autoPlay playsInline /> : <p className="quiet">{t('session.clipPending')}</p>}
      {views.length > 1 && (
        <div className="chips" role="group" aria-label={t('nav.cameras')}>
          {views.map((v) => <button key={v.id} className={`chip ${v.id === view ? 'on' : ''}`} aria-pressed={v.id === view} onClick={() => setView(v.id)}>{v.name}</button>)}
        </div>
      )}
      {event.before.length > 0 && (
        <section className="stack">
          <h3 className="row">{t('before.title')}<Help>{t('before.help')}</Help></h3>
          <p>{event.before.map((b) => t('before.item', { name: b.name, time: duration(Math.max(1, b.seconds)) })).join(', ')}</p>
        </section>
      )}
      <section className="stack">
        <h3 className="row">{t('label.title')}<Help>{t('label.help')}</Help></h3>
        {labels.length > 0 && (
          <div className="chips">
            {labels.map((l) => (
              <button key={l} className="chip on" disabled={save.isPending} aria-label={t('label.remove', { name: l })} onClick={() => save.mutate(labels.filter((o) => o !== l))}>{l}<X size={15} aria-hidden /></button>
            ))}
          </div>
        )}
        <form onSubmit={submit}>
          <div className="field">
            <div className="row">
              <input className="grow" value={text} onChange={(e) => setText(e.target.value)} maxLength={30} placeholder={t('label.placeholder')} aria-label={t('label.add')} autoComplete="off" />
              <button disabled={save.isPending || !text.trim()}>{t('label.add')}</button>
            </div>
          </div>
        </form>
        {(known.length > 0 || suggested) && (
          <div className="chips">
            {suggested && <button className="chip on" disabled={save.isPending} onClick={() => save.mutate([suggested])}><Plus size={15} aria-hidden />{t('label.suggested', { name: suggested })}</button>}
            {known.filter((l) => l.name !== suggested).map((l) => <button key={l.name} className="chip" disabled={save.isPending} onClick={() => save.mutate([...labels, l.name])}><Plus size={15} aria-hidden />{l.name}</button>)}
          </div>
        )}
      </section>
      <ErrorNote error={save.error} />
      <div className="actions">
        {link && <Link className="button" to={`/history/${session}`}>{t('label.session')}</Link>}
        <button onClick={onClose}>{t('cameras.close')}</button>
      </div>
    </Dialog>
  )
}

/** Labels in a list, only to read. */
export function Tags({ labels }: { labels: string[] }) {
  return labels.length > 0 && <span className="tags">{labels.map((l) => <span key={l}>{l}</span>)}</span>
}
