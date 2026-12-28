import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Bell, ChevronRight, Plus } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Confirm, Dialog, ErrorNote, Help } from '../components/ui'
import { api, type OwnState, type States as Data } from '../lib/api'

type Change = { profile: string; calm: Record<string, boolean>; own: OwnState[] }
const OWN = 'own'
const RESTING = 'resting'

/** What counts as calm. Profiles, kinds and templates come from the server. */
export default function States() {
  const { t } = useTranslation()
  const client = useQueryClient()
  const { data, error } = useQuery({ queryKey: ['states'], queryFn: () => api<Data>('GET', '/states') })
  const set = useMutation({
    mutationFn: (v: Change) => api<Data>('PUT', '/states', v),
    // All numbers of all sessions depend on it.
    onSettled: () => client.invalidateQueries(),
  })
  const [editing, setEditing] = useState<OwnState | null>(null)
  const [deleting, setDeleting] = useState<OwnState | null>(null)
  const title = <h1 className="row">{t('states.title')}<Help>{t('states.help')}</Help></h1>
  if (!data) return <>{title}<ErrorNote error={error} /></>

  const saved: Change = { profile: data.profile, calm: Object.fromEntries(data.rated.map((r) => [r.kind, r.own])), own: data.own }
  const now = set.isPending ? set.variables : saved
  const change = (v: Partial<Change>, done?: () => void) => set.mutate({ ...now, ...v }, { onSuccess: done })
  const dialogs = !!editing || !!deleting
  const nameOf = (kind: string) => data.kinds.find((k) => k.kind === kind)?.name ?? kind
  const rule = (s: OwnState) => {
    const when = s.when.map(nameOf).join(t('states.or'))
    const minutes = t('states.minutes', { count: s.minutes })
    return t(s.times ? 'states.ruleOften' : s.minutes ? 'states.ruleLasts' : 'states.ruleNow', { when, times: s.times, minutes })
  }
  const store = (s: OwnState) => change({ own: s.id ? data.own.map((o) => (o.id === s.id ? s : o)) : [...data.own, s] }, () => setEditing(null))

  return (
    <>
      {title}
      {!dialogs && <ErrorNote error={error ?? set.error} />}
      <div className="halves">
        <section className="stack">
          <h2 id="profile">{t('states.profile')}</h2>
          <div className="card list" role="radiogroup" aria-labelledby="profile">
            {data.profiles.map((p) => (
              <label key={p.id} className="row pick">
                <input type="radio" name="profile" checked={now.profile === p.id} disabled={set.isPending} onChange={() => change({ profile: p.id })} />
                <span className="grow"><strong>{p.name}</strong><span className="quiet">{p.text}</span></span>
              </label>
            ))}
          </div>
          {now.profile === OWN && (
            <ul className="card list">
              {data.rated.map((r) => (
                <li key={r.kind} className="row"><span className="grow">{r.name}</span>
                  <Rating label={r.name} calm={now.calm[r.kind]} busy={set.isPending} onChange={(calm) => change({ calm: { ...now.calm, [r.kind]: calm } })} />
                </li>
              ))}
            </ul>
          )}
        </section>
        <section className="stack">
          <h2 className="row">{t('states.own')}<Help>{t('states.ownHelp')}</Help></h2>
          <ul className="card list">
            {data.own.map((s) => (
              <li key={s.id}>
                <button onClick={() => { set.reset(); setEditing(s) }}>
                  <span className={`dot ${s.calm ? 'calm' : 'sound'}`} role="img" aria-label={t(s.calm ? 'states.calm' : 'states.restless')} />
                  <span className="grow"><strong>{s.name}</strong><span className="quiet">{rule(s)}</span></span>
                  {s.notify && <Bell size={18} role="img" aria-label={t('states.withMessage')} />}
                  <ChevronRight size={18} aria-hidden />
                </button>
              </li>
            ))}
            {data.own.length < data.maxStates && (
              <li>
                <button onClick={() => { set.reset(); setEditing({ id: 0, name: '', when: [], times: 0, minutes: 0, calm: false, notify: true }) }}>
                  <Plus size={18} aria-hidden /><strong className="grow">{t('states.add')}</strong>
                </button>
              </li>
            )}
          </ul>
        </section>
      </div>
      {editing && (
        <Editor key={editing.id} state={editing} data={data} busy={set.isPending} error={set.error} onSave={store} onClose={() => setEditing(null)}
          onDelete={() => { setDeleting(editing); setEditing(null) }} />
      )}
      {deleting && (
        <Confirm title={t('states.deleteTitle', { name: deleting.name })} text={t('states.deleteText')} action={t('states.delete')} busy={set.isPending}
          onConfirm={() => change({ own: data.own.filter((o) => o.id !== deleting.id) }, () => setDeleting(null))} onClose={() => setDeleting(null)} />
      )}
    </>
  )
}

function Rating({ label, calm, busy, onChange }: { label: string; calm: boolean; busy?: boolean; onChange: (calm: boolean) => void }) {
  const { t } = useTranslation()
  return (
    <span className="switch" role="group" aria-label={label}>
      {[true, false].map((v) => (
        <button key={String(v)} type="button" aria-pressed={calm === v} disabled={busy} className={v ? '' : 'restless'} onClick={() => calm !== v && onChange(v)}>{t(v ? 'states.calm' : 'states.restless')}</button>
      ))}
    </span>
  )
}

function Line({ label, help, children }: { label: string; help?: string; children: ReactNode }) {
  return <div className="line" role="group" aria-label={label}><strong>{label}{help && <Help>{help}</Help>}</strong><div>{children}</div></div>
}

function Editor({ state, data, busy, error, onSave, onDelete, onClose }: { state: OwnState; data: Data; busy: boolean; error: Error | null; onSave: (s: OwnState) => void; onDelete: () => void; onClose: () => void }) {
  const { t } = useTranslation()
  const [s, setState] = useState(state)
  const set = (v: Partial<OwnState>) => setState({ ...s, ...v })
  const mode = s.times ? 'often' : s.minutes ? 'lasts' : 'now'
  const choose = (m: string) => set({ times: m === 'often' ? 3 : 0, minutes: m === 'now' ? 0 : s.minutes || 10 })
  // Resting cannot happen several times, it only goes on.
  const modes = s.when.includes(RESTING) ? ['now', 'lasts'] : ['now', 'often', 'lasts']
  const toggle = (kind: string) => {
    const when = data.kinds.map((k) => k.kind).filter((k) => (k === kind) !== s.when.includes(k))
    set({ when, times: when.includes(RESTING) ? 0 : s.times })
  }
  // A number that is not among the choices must not change by itself.
  const including = (list: number[], v: number) => [...new Set([...list, v])].sort((a, b) => a - b)
  return (
    <Dialog wide title={t(state.id ? 'states.edit' : 'states.add')} onClose={onClose}>
      <form onSubmit={(e) => { e.preventDefault(); onSave(s) }}>
        <div>
          {!state.id && (
            <Line label={t('states.template')}>
              {data.templates.map((x) => <button key={x.name} type="button" className="chip" onClick={() => setState({ ...x, id: 0 })}>{x.name}</button>)}
            </Line>
          )}
          <Line label={t('states.name')}>
            <input className="grow" aria-label={t('states.name')} value={s.name} maxLength={40} required placeholder={t('states.namePlaceholder')} onChange={(e) => set({ name: e.target.value })} />
          </Line>
          <Line label={t('states.when')} help={t('states.whenHelp')}>
            {data.kinds.map((k) => <button key={k.kind} type="button" className={`chip${s.when.includes(k.kind) ? ' on' : ''}`} aria-pressed={s.when.includes(k.kind)} onClick={() => toggle(k.kind)}>{k.name}</button>)}
          </Line>
          <Line label={t('states.condition')}>
            <select aria-label={t('states.condition')} value={mode} onChange={(e) => choose(e.target.value)}>
              {modes.map((m) => <option key={m} value={m}>{t(`states.${m}`)}</option>)}
            </select>
            {mode === 'often' && (
              <select aria-label={t('states.timesLabel')} value={s.times} onChange={(e) => set({ times: Number(e.target.value) })}>
                {including(data.times, s.times).map((n) => <option key={n} value={n}>{t('states.times', { count: n })}</option>)}
              </select>
            )}
            {mode !== 'now' && (
              <>
                <span className="quiet">{t(mode === 'often' ? 'states.in' : 'states.atLeast')}</span>
                <select aria-label={t('states.minutesLabel')} value={s.minutes} onChange={(e) => set({ minutes: Number(e.target.value) })}>
                  {including(data.minutes, s.minutes).map((n) => <option key={n} value={n}>{t('states.minutes', { count: n })}</option>)}
                </select>
              </>
            )}
          </Line>
          <Line label={t('states.rating')}><Rating label={t('states.rating')} calm={s.calm} onChange={(calm) => set({ calm })} /></Line>
          <Line label={t('states.notify')} help={t('states.notifyHelp')}>
            <input type="checkbox" role="switch" aria-label={t('states.notify')} checked={s.notify} onChange={(e) => set({ notify: e.target.checked })} />
          </Line>
        </div>
        <ErrorNote error={error} />
        <div className="actions">
          {!!state.id && <button type="button" className="remove" onClick={onDelete}>{t('states.delete')}</button>}
          <button type="button" onClick={onClose}>{t('cameras.cancel')}</button>
          <button className="primary" disabled={busy || !s.name.trim() || !s.when.length}>{t('states.save')}</button>
        </div>
      </form>
    </Dialog>
  )
}
