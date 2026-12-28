import { useMutation, useQuery } from '@tanstack/react-query'
import { Pencil, Plus, QrCode, Trash2 } from 'lucide-react'
import QRCode from 'qrcode'
import { useEffect, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { Battery } from '../components/Battery'
import { headline, Meters } from '../components/CameraCard'
import { Confirm, Dialog, ErrorNote, Help } from '../components/ui'
import { api, type Camera, type Setup, type State } from '../lib/api'

function Connect({ camera, onClose }: { camera: Camera; onClose: () => void }) {
  const { t } = useTranslation()
  const [code, setCode] = useState('')
  const link = useQuery({ queryKey: ['link', camera.id], queryFn: () => api<{ url: string }>('GET', `/cameras/${camera.id}/link`) })
  const url = link.data?.url
  useEffect(() => {
    if (url) void QRCode.toDataURL(url, { width: 560, margin: 2 }).then(setCode)
  }, [url])
  if (!link.data) return <ErrorNote error={link.error} />
  return (
    <Dialog title={t('cameras.connectTitle', { name: camera.name })} onClose={onClose}>
      {url ? (
        <>
          <p>{t('cameras.connectText')} <Help>{t('cameras.connectHelp')}</Help></p>
          {code && <img className="qr" src={code} alt={t('cameras.connect')} />}
        </>
      ) : <p>{t('cameras.lanOff')}</p>}
      <div className="actions">
        <Link to={`/film/${camera.id}`} className="button">{t('cameras.filmHere')}</Link>
        <button className="primary" onClick={onClose}>{t('cameras.close')}</button>
      </div>
    </Dialog>
  )
}

function Add({ setup, onClose, onAdded }: { setup: Setup; onClose: () => void; onAdded: (id: string, publishes: boolean) => void }) {
  const { t } = useTranslation()
  const [picked, setPicked] = useState('')
  const kind = setup.kinds.find((k) => k.kind === picked) ?? setup.kinds[0]
  // The field the server asked for after the first try, such as a code from a mail.
  const [asked, setAsked] = useState('')
  const fields = kind.fields.filter((f) => !f.later || f.key === asked)
  const add = useMutation({
    mutationFn: (body: object) => api<{ id?: string; ask?: string }>('POST', '/cameras', body),
    onSuccess: ({ id, ask }) => { if (id) onAdded(id, kind.publishes); else setAsked(ask ?? '') },
  })
  const submit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    const f = new FormData(e.currentTarget)
    add.mutate({ name: f.get('name'), kind: kind.kind, config: Object.fromEntries(fields.map((x) => [x.key, f.get(`config.${x.key}`)])) })
  }
  return (
    <Dialog title={t('cameras.add')} onClose={onClose}>
      <form onSubmit={submit}>
        <fieldset>
          <legend>{t('cameras.kind')}</legend>
          <div className="choice">
            {setup.kinds.map((k) => (
              <label key={k.kind}><input type="radio" name="kind" checked={kind === k} onChange={() => { setPicked(k.kind); setAsked(''); add.reset() }} />{k.name}</label>
            ))}
          </div>
        </fieldset>
        <label className="field">{t('cameras.name')}<input name="name" required maxLength={60} placeholder={t('cameras.namePlaceholder')} autoComplete="off" /></label>
        {fields.map((f) => {
          const id = `config.${f.key}`
          return (
            <div key={kind.kind + f.key} className="field">
              <span><label htmlFor={id}>{f.label}</label>{f.help && !f.later && <Help>{f.help}</Help>}</span>
              {f.later && <p className="quiet">{f.help}</p>}
              {f.type === 'choice'
                ? <select id={id} name={id}>{f.options.map((o) => <option key={o}>{o}</option>)}</select>
                : <input id={id} name={id} required autoFocus={f.later} type={f.type === 'secret' ? 'password' : 'text'} placeholder={f.placeholder} autoComplete="off" autoCapitalize="off" spellCheck={false} />}
            </div>
          )
        })}
        <ErrorNote error={add.error} />
        <div className="actions">
          <button type="button" onClick={onClose}>{t('cameras.cancel')}</button>
          <button className="primary" disabled={add.isPending}>{t('cameras.save')}</button>
        </div>
      </form>
    </Dialog>
  )
}

function Rename({ camera, onClose }: { camera: Camera; onClose: () => void }) {
  const { t } = useTranslation()
  const save = useMutation({ mutationFn: (name: string) => api('PUT', `/cameras/${camera.id}`, { name }), onSuccess: onClose })
  const submit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    save.mutate(String(new FormData(e.currentTarget).get('name')))
  }
  return (
    <Dialog title={t('cameras.renameTitle', { name: camera.name })} onClose={onClose}>
      <form onSubmit={submit}>
        <label className="field">{t('cameras.name')}<input name="name" required maxLength={60} defaultValue={camera.name} autoComplete="off" autoFocus onFocus={(e) => e.target.select()} /></label>
        <ErrorNote error={save.error} />
        <div className="actions">
          <button type="button" onClick={onClose}>{t('cameras.cancel')}</button>
          <button className="primary" disabled={save.isPending}>{t('cameras.renameSave')}</button>
        </div>
      </form>
    </Dialog>
  )
}

export default function Cameras({ state }: { state: State | null }) {
  const { t } = useTranslation()
  const { data: setup } = useQuery({ queryKey: ['setup'], queryFn: () => api<Setup>('GET', '/setup') })
  const [adding, setAdding] = useState(() => location.search === '?add')
  const [connect, setConnect] = useState('')
  const [renaming, setRenaming] = useState<Camera | null>(null)
  const [removing, setRemoving] = useState<Camera | null>(null)
  const remove = useMutation({ mutationFn: (id: string) => api('DELETE', `/cameras/${id}`), onSettled: () => setRemoving(null) })
  if (!state || !setup) return null
  const connecting = state.cameras.find((c) => c.id === connect)
  return (
    <>
      <div className="row">
        <h1 className="grow">{t('nav.cameras')}</h1>
        {setup.admin && <button className="primary" onClick={() => setAdding(true)}><Plus size={18} aria-hidden />{t('cameras.add')}</button>}
      </div>
      <ErrorNote error={remove.error} />
      {state.cameras.length > 0 && (
        <ul className="card list">
          {state.cameras.map((c) => {
            const h = headline(c)
            return (
              <li key={c.id} className="row">
                <span className={`dot ${h.tone}`} />
                <span className="grow"><strong className="named">{c.name}<Battery camera={c} /></strong><span className="quiet">{c.kindName && `${c.kindName}, `}{t(h.text)}{c.picture && !c.dog && `, ${t('status.noDog')}`}</span><Meters camera={c} /></span>
                {setup.admin && c.publishes && <button className="icon" aria-label={t('cameras.connect')} title={t('cameras.connect')} onClick={() => setConnect(c.id)}><QrCode size={20} aria-hidden /></button>}
                {setup.admin && <button className="icon" aria-label={t('cameras.rename')} title={t('cameras.rename')} onClick={() => setRenaming(c)}><Pencil size={20} aria-hidden /></button>}
                {setup.admin && <button className="icon" aria-label={t('cameras.remove')} title={t('cameras.remove')} onClick={() => setRemoving(c)}><Trash2 size={20} aria-hidden /></button>}
              </li>
            )
          })}
        </ul>
      )}
      {adding && setup.admin && <Add setup={setup} onClose={() => setAdding(false)} onAdded={(id, publishes) => { setAdding(false); if (publishes) setConnect(id) }} />}
      {connecting && <Connect camera={connecting} onClose={() => setConnect('')} />}
      {renaming && <Rename camera={renaming} onClose={() => setRenaming(null)} />}
      {removing && <Confirm title={t('cameras.removeTitle', { name: removing.name })} text={t('cameras.removeText')} action={t('cameras.remove')}
        busy={remove.isPending} onConfirm={() => remove.mutate(removing.id)} onClose={() => setRemoving(null)} />}
    </>
  )
}
