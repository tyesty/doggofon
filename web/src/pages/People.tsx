import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ChevronRight, CircleUser, Clock, Copy, Link2, Plus, Share, Trash2 } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { api, type Setup } from '../lib/api'
import { Confirm, Dialog, ErrorNote, Help } from '../components/ui'

type Person = { id: string; name: string; admin: boolean; passkeys: number; password: boolean; invited: string | null; self: boolean }

/** Everybody who may sign in; a sign-in provider keeps its own list. */
export default function People({ setup }: { setup: Setup }) {
  const { t } = useTranslation()
  return (
    <>
      <h1>{t('people.title')}<Help>{t('people.help')}</Help></h1>
      {setup.people && <Accounts />}
      {setup.provider && <p className="card">{t(setup.people ? 'people.providerToo' : 'people.provider', { provider: setup.provider })}</p>}
    </>
  )
}

function Accounts() {
  const { t } = useTranslation()
  const { data, error } = useQuery({ queryKey: ['people'], queryFn: () => api<Person[]>('GET', '/people') })
  const [inviting, setInviting] = useState(false)
  const [open, setOpen] = useState('')
  const person = data?.find((p) => p.id === open)
  const about = (p: Person) => {
    const days = p.invited ? Math.max(1, Math.ceil((Date.parse(p.invited) - Date.now()) / 86400e3)) : 0
    const ways = [p.passkeys > 0 && t('people.passkey'), p.password && t('people.password')].filter(Boolean)
    const state = days ? t('people.invited', { count: days }) : ways.length ? ways.join(', ') : t('people.lapsed')
    return `${t(p.admin ? 'people.admin' : 'people.viewer')}, ${state}`
  }
  return (
    <>
      <ErrorNote error={error} />
      {data && (
        <ul className="card list">
          {data.map((p) => (
            <li key={p.id}><button onClick={() => setOpen(p.id)}><span className="quiet" aria-hidden>{p.invited ? <Clock size={22} /> : <CircleUser size={22} />}</span>
              <span className="grow"><strong>{p.name}</strong><span className="quiet">{about(p)}</span></span><ChevronRight size={18} aria-hidden /></button></li>
          ))}
        </ul>
      )}
      <button className="primary" onClick={() => setInviting(true)}><Plus size={18} aria-hidden />{t('people.invite')}</button>
      {inviting && <Inviting onClose={() => setInviting(false)} />}
      {person && <Details person={person} about={about(person)} onClose={() => setOpen('')} />}
    </>
  )
}

function Rights({ checked, onChange, disabled }: { checked: boolean; onChange: (on: boolean) => void; disabled?: boolean }) {
  const { t } = useTranslation()
  return (
    <div className="row">
      <label className="row grow"><span className="grow">{t('people.rights')}</span><input type="checkbox" role="switch" checked={checked} disabled={disabled} onChange={(e) => onChange(e.target.checked)} /></label>
      <Help>{t('people.rightsHelp')}</Help>
    </div>
  )
}

/** A link or key is shown once; the server only keeps its hash. */
function Once({ value, label, text, onClose }: { value: string; label: string; text: string; onClose: () => void }) {
  const { t } = useTranslation()
  const [copied, setCopied] = useState(false)
  return (
    <>
      <p>{text}</p>
      <label className="field">{label}<input readOnly value={value} onFocus={(e) => e.target.select()} /></label>
      <div className="actions">
        {'share' in navigator && <button onClick={() => void navigator.share(value.startsWith('http') ? { url: value } : { text: value }).catch(() => {})}><Share size={18} aria-hidden />{t('people.share')}</button>}
        {!!navigator.clipboard && <button onClick={() => void navigator.clipboard.writeText(value).then(() => setCopied(true))}><Copy size={18} aria-hidden />{t(copied ? 'account.copied' : 'people.copy')}</button>}
        <button className="primary" onClick={onClose}>{t('people.done')}</button>
      </div>
    </>
  )
}

function Inviting({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const [admin, setAdmin] = useState(false)
  const add = useMutation({
    mutationFn: (name: unknown) => api<{ link: string }>('POST', '/people', { name, admin }),
    onSuccess: () => client.invalidateQueries({ queryKey: ['people'] }),
  })
  const submit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    add.mutate(new FormData(e.currentTarget).get('name'))
  }
  return (
    <Dialog title={t('people.inviteTitle')} onClose={onClose}>
      {add.data ? <Once value={add.data.link} label={t('people.link')} text={t('people.once')} onClose={onClose} /> : (
        <form onSubmit={submit}>
          <label className="field">{t('cameras.name')}<input name="name" required maxLength={40} autoComplete="off" /></label>
          <Rights checked={admin} onChange={setAdmin} />
          <ErrorNote error={add.error} />
          <div className="actions">
            <button type="button" onClick={onClose}>{t('cameras.cancel')}</button>
            <button className="primary" disabled={add.isPending}>{t('people.create')}</button>
          </div>
        </form>
      )}
    </Dialog>
  )
}

function Details({ person, about, onClose }: { person: Person; about: string; onClose: () => void }) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const [removing, setRemoving] = useState(false)
  const done = () => client.invalidateQueries({ queryKey: ['people'] })
  const rights = useMutation({ mutationFn: (admin: boolean) => api('PUT', `/people/${person.id}`, { admin }), onSettled: done })
  const link = useMutation({ mutationFn: () => api<{ link: string }>('POST', `/people/${person.id}/link`), onSuccess: done })
  const remove = useMutation({ mutationFn: () => api('DELETE', `/people/${person.id}`), onSuccess: () => { onClose(); return done() }, onError: () => setRemoving(false) })
  if (removing)
    return <Confirm title={t('people.removeTitle', { name: person.name })} text={t('people.removeText')} action={t('cameras.remove')} busy={remove.isPending} onConfirm={() => remove.mutate()} onClose={() => setRemoving(false)} />
  return (
    <Dialog title={person.name} onClose={onClose}>
      {link.data ? <Once value={link.data.link} label={t('people.link')} text={t('people.once')} onClose={onClose} /> : (
        <>
          <p className="quiet">{about}</p>
          {!person.self && <Rights checked={rights.isPending ? rights.variables : person.admin} disabled={rights.isPending} onChange={(on) => rights.mutate(on)} />}
          <ErrorNote error={rights.error ?? link.error ?? remove.error} />
          <div className="row">
            <button className="grow" disabled={link.isPending} onClick={() => link.mutate()}><Link2 size={18} aria-hidden />{t('people.newLink')}</button>
            <Help>{t('people.newLinkHelp')}</Help>
          </div>
          <div className="actions">
            {!person.self && <button onClick={() => setRemoving(true)}><Trash2 size={18} aria-hidden />{t('cameras.remove')}</button>}
            <button className="primary" onClick={onClose}>{t('cameras.close')}</button>
          </div>
        </>
      )}
    </Dialog>
  )
}
