import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Bell, BellOff, Check, ChevronRight, Send, Server as ServerIcon, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api, ApiError } from '../lib/api'
import { clock, day } from '../lib/format'
import { Confirm, Dialog, ErrorNote, Help } from './ui'

type PushState = { own: boolean; set: boolean; sent: string | null; problem: string }

/** Whether notifications reach the app. */
export function Push() {
  const { t } = useTranslation()
  const client = useQueryClient()
  const { data, error } = useQuery({ queryKey: ['push'], queryFn: () => api<PushState>('GET', '/push'), refetchInterval: 30e3 })
  const done = () => client.invalidateQueries({ queryKey: ['push'] })
  const test = useMutation({ mutationFn: () => api('POST', '/push/test'), onSettled: done })
  if (!data) return <ErrorNote error={error} />
  const sent = () => {
    if (!data.sent) return ''
    const today = new Date(data.sent).toDateString() === new Date().toDateString()
    return t(today ? 'push.sent' : 'push.sentDay', { time: clock(data.sent), day: day(data.sent) })
  }
  return (
    <>
      <h2>{t('push.title')}{!data.own && <Help>{t('push.help')}</Help>}</h2>
      <div className="card stack">
        <div className="row">
          <span className="quiet" aria-hidden>{data.set ? <Bell size={22} /> : <BellOff size={22} />}</span>
          <span className="grow"><strong className="block">{t(data.set ? 'push.on' : 'push.off')}</strong>{(data.sent || !data.set) && <span className="quiet">{data.set ? sent() : t('push.offText')}</span>}</span>
        </div>
        {data.problem && <ErrorNote error={new ApiError(data.problem)} />}
        {!data.problem && <ErrorNote error={test.error} />}
        {data.set && <div className="row"><button disabled={test.isPending} onClick={() => test.mutate()}>{test.isSuccess ? <Check size={18} aria-hidden /> : <Send size={18} aria-hidden />}{t(test.isSuccess ? 'push.tested' : 'push.test')}</button></div>}
      </div>
    </>
  )
}

type Joining = { open: boolean; today: number; unusual: boolean }

/** Whether the relay lets new servers in. */
function Door() {
  const { t } = useTranslation()
  const client = useQueryClient()
  const { data } = useQuery({ queryKey: ['joining'], queryFn: () => api<Joining>('GET', '/servers/joining') })
  const open = useMutation({ mutationFn: (on: boolean) => api('PUT', '/servers/joining', { open: on }), onSettled: () => client.invalidateQueries({ queryKey: ['joining'] }) })
  if (!data) return null
  return (
    <div className="card stack">
      <div className="row">
        <label className="row grow">
          <span className="grow"><strong className="block">{t('servers.joining')}</strong>{data.today > 0 && <span className="quiet">{t('servers.today', { count: data.today })}</span>}</span>
          <input type="checkbox" role="switch" checked={open.isPending ? open.variables : data.open} disabled={open.isPending} onChange={(e) => open.mutate(e.target.checked)} />
        </label>
        <Help>{t('servers.joiningHelp')}</Help>
      </div>
      <ErrorNote error={open.error} />
    </div>
  )
}

type Server = { id: number; name: string; created: number; seen: number; blocked: boolean }

/** The servers that get tokens from the relay. */
export function Servers() {
  const { t } = useTranslation()
  const client = useQueryClient()
  const { data, error } = useQuery({ queryKey: ['servers'], queryFn: () => api<Server[]>('GET', '/servers') })
  const [id, setOpen] = useState(0)
  const open = data?.find((s) => s.id === id)
  const done = () => client.invalidateQueries({ queryKey: ['servers'] })
  const remove = useMutation({ mutationFn: (id: number) => api('DELETE', `/servers/${id}`), onSettled: () => { setOpen(0); return done() } })
  const seen = (s: Server) => {
    const at = new Date(s.seen * 1000).toISOString()
    return s.seen ? t('servers.seen', { day: day(at), time: clock(at) }) : t('servers.never')
  }
  return (
    <>
      <h2>{t('servers.title')}<Help>{t('servers.help')}</Help></h2>
      <ErrorNote error={error ?? remove.error} />
      <Door />
      {data?.length === 0 && <p className="card quiet">{t('servers.none')}</p>}
      {!!data?.length && (
        <ul className="card list">
          {data.map((s) => (
            <li key={s.id}><button onClick={() => { remove.reset(); setOpen(s.id) }}><span className="quiet" aria-hidden><ServerIcon size={22} /></span>
              <span className="grow"><strong>{s.name}</strong><span className="quiet">{s.blocked ? t('servers.blocked') : seen(s)}</span></span><ChevronRight size={18} aria-hidden /></button></li>
          ))}
        </ul>
      )}
      {open && <Details server={open} about={seen(open)} busy={remove.isPending} onRemove={() => remove.mutate(open.id)} onClose={() => setOpen(0)} />}
    </>
  )
}

function Details({ server, about, busy, onRemove, onClose }: { server: Server; about: string; busy: boolean; onRemove: () => void; onClose: () => void }) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const [removing, setRemoving] = useState(false)
  const allow = useMutation({ mutationFn: (on: boolean) => api('PUT', `/servers/${server.id}`, { blocked: !on }), onSettled: () => client.invalidateQueries({ queryKey: ['servers'] }) })
  if (removing)
    return <Confirm title={t('servers.removeTitle', { name: server.name })} text={t('servers.removeText')} action={t('cameras.remove')} busy={busy} onConfirm={onRemove} onClose={() => setRemoving(false)} />
  return (
    <Dialog title={server.name} onClose={onClose}>
      <p className="quiet">{about}</p>
      <div className="row">
        <label className="row grow"><span className="grow">{t('servers.allowed')}</span><input type="checkbox" role="switch" checked={allow.isPending ? allow.variables : !server.blocked} disabled={allow.isPending} onChange={(e) => allow.mutate(e.target.checked)} /></label>
        <Help>{t('servers.allowedHelp')}</Help>
      </div>
      <ErrorNote error={allow.error} />
      <div className="actions">
        <button onClick={() => setRemoving(true)}><Trash2 size={18} aria-hidden />{t('cameras.remove')}</button>
        <button className="primary" onClick={onClose}>{t('cameras.close')}</button>
      </div>
    </Dialog>
  )
}
