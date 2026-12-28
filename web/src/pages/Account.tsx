import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Copy, KeyRound, LogOut, Plus, Trash2 } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Enroll } from '../components/Enroll'
import { Confirm, Dialog, ErrorNote, Help } from '../components/ui'
import { api, type Setup } from '../lib/api'
import { day } from '../lib/format'

type Token = { id: number; name: string; owner: string; created: string; used?: string }

function NewToken({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const [copied, setCopied] = useState(false)
  const add = useMutation({
    mutationFn: (name: unknown) => api<{ token: string }>('POST', '/tokens', { name }),
    onSuccess: () => client.invalidateQueries({ queryKey: ['tokens'] }),
  })
  const submit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    add.mutate(new FormData(e.currentTarget).get('name'))
  }
  return (
    <Dialog title={t('account.add')} onClose={onClose}>
      {add.data ? (
        <>
          <p>{t('account.once')}</p>
          <label className="field">{t('account.address')}<input readOnly value={location.origin} onFocus={(e) => e.target.select()} /></label>
          <label className="field">{t('account.token')}<input readOnly value={add.data.token} onFocus={(e) => e.target.select()} /></label>
          <div className="actions">
            <button onClick={() => navigator.clipboard.writeText(add.data.token).then(() => setCopied(true))}><Copy size={18} aria-hidden />{t(copied ? 'account.copied' : 'account.copy')}</button>
            <button className="primary" onClick={onClose}>{t('cameras.close')}</button>
          </div>
        </>
      ) : (
        <form onSubmit={submit}>
          <label className="field">{t('cameras.name')}<input name="name" required maxLength={60} placeholder={t('account.placeholder')} autoComplete="off" /></label>
          <ErrorNote error={add.error} />
          <div className="actions">
            <button type="button" onClick={onClose}>{t('cameras.cancel')}</button>
            <button className="primary" disabled={add.isPending}>{t('account.create')}</button>
          </div>
        </form>
      )}
    </Dialog>
  )
}

export default function Account({ setup }: { setup: Setup }) {
  return (
    <>
      {setup.user && <Me name={setup.user.name} />}
      {setup.user?.account && <Ways />}
      {setup.user && setup.admin && <Assistants />}
    </>
  )
}

/** Passkey and password of one's own account. */
function Ways() {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [done, setDone] = useState(false)
  const { data } = useQuery({ queryKey: ['methods'], queryFn: () => api<{ passkeys: boolean }>('GET', '/auth/methods') })
  return (
    <>
      <div className="row">
        <h2 className="grow row">{t('enroll.title')}<Help>{t('enroll.help')}</Help></h2>
        <button disabled={!data} onClick={() => { setDone(false); setOpen(true) }}><KeyRound size={18} aria-hidden />{t('enroll.change')}</button>
      </div>
      {done && <p className="notice" role="status">{t('enroll.done')}</p>}
      {open && data && <Dialog title={t('enroll.add')} onClose={() => setOpen(false)}><Enroll passkeys={data.passkeys} claim={() => ({})} onDone={() => { setOpen(false); setDone(true) }} /></Dialog>}
    </>
  )
}

function Me({ name }: { name: string }) {
  const { t } = useTranslation()
  const [failed, setFailed] = useState<Error | null>(null)
  const signOut = async () => {
    try {
      const r = await fetch('/auth/logout', { method: 'POST' })
      if (!r.ok) throw new Error('internal')
      location.assign('/')
    } catch {
      setFailed(new Error('offline'))
    }
  }
  return (
    <>
      <div className="row">
        <h1 className="grow">{name}</h1>
        <button onClick={signOut}><LogOut size={18} aria-hidden />{t('account.signOut')}</button>
      </div>
      <ErrorNote error={failed} />
    </>
  )
}

/** Which assistants have access. */
function Assistants() {
  const { t } = useTranslation()
  const client = useQueryClient()
  const [adding, setAdding] = useState(false)
  const [revoking, setRevoking] = useState<Token | null>(null)
  const { data, error } = useQuery({ queryKey: ['tokens'], queryFn: () => api<Token[]>('GET', '/tokens') })
  const revoke = useMutation({
    mutationFn: (id: number) => api('DELETE', `/tokens/${id}`),
    onSuccess: () => client.invalidateQueries({ queryKey: ['tokens'] }),
    onSettled: () => setRevoking(null),
  })
  return (
    <>
      <ErrorNote error={error ?? revoke.error} />
      <div className="row">
        <h2 className="grow row">{t('account.assistants')}<Help>{t('account.help')}</Help></h2>
        <button onClick={() => setAdding(true)}><Plus size={18} aria-hidden />{t('account.add')}</button>
      </div>
      {data?.length === 0 && <p className="quiet">{t('account.none')}</p>}
      {!!data?.length && (
        <ul className="card list">
          {data.map((k) => (
            <li key={k.id} className="row">
              <span className="grow"><strong>{k.name}</strong><span className="quiet">{t('account.by', { name: k.owner, date: day(k.created) })}, {k.used ? t('account.used', { date: day(k.used) }) : t('account.unused')}</span></span>
              <button className="icon" aria-label={t('account.revoke')} title={t('account.revoke')} onClick={() => setRevoking(k)}><Trash2 size={20} aria-hidden /></button>
            </li>
          ))}
        </ul>
      )}
      {adding && <NewToken onClose={() => setAdding(false)} />}
      {revoking && <Confirm title={t('account.revokeTitle', { name: revoking.name })} text={t('account.revokeText')} action={t('account.revoke')}
        busy={revoke.isPending} onConfirm={() => revoke.mutate(revoking.id)} onClose={() => setRevoking(null)} />}
    </>
  )
}
